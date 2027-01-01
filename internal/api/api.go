// Package api exposes the app-scoped REST API and mounts the embedded web UI.
// All /api routes need the API token or an OpsAPI sign-in (internal/opsauth);
// /healthz and the UI do not.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/deployer"
	"github.com/example/ring-promoter/internal/metrics"
	"github.com/example/ring-promoter/internal/opsauth"
	"github.com/example/ring-promoter/internal/pipeline"
	"github.com/example/ring-promoter/internal/promoter"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
)

// BuildInfo carries version metadata baked into the binary at build time.
type BuildInfo struct {
	Version   string
	Commit    string
	BuildTime string
}

// Server wires the promoter, auth token and UI into an http.Handler.
type Server struct {
	prom      *promoter.Promoter
	token     string
	prodPass  string
	log       *slog.Logger
	ui        http.Handler
	opTimeout time.Duration
	jobs      *JobManager
	build     BuildInfo
	startedAt time.Time
	diag      Diagnoser
	histDiag  historyDiagnoses
	plans     testPlans
	cors      CORSPolicy
	signIn    *opsauth.Auth // nil = "Login with OpsAPI" is off
	pipes     *pipeline.Manager
	rollouts  rollouts
}

// NewServer constructs an API server. ui serves the embedded web assets and
// opTimeout bounds each mutating operation. build carries version metadata
// surfaced on /version. prodPass, when non-empty, is additionally required to
// deploy anything to the last (production) ring. diag, when non-nil, enables
// AI diagnosis of failed jobs.
func NewServer(prom *promoter.Promoter, token, prodPass string, ui http.Handler, opTimeout time.Duration, log *slog.Logger, build BuildInfo, diag Diagnoser) *Server {
	if log == nil {
		log = slog.Default()
	}
	if opTimeout <= 0 {
		opTimeout = 10 * time.Minute
	}
	s := &Server{prom: prom, token: token, prodPass: prodPass, ui: ui, opTimeout: opTimeout, log: log, jobs: NewJobManager(), build: build, startedAt: time.Now(), diag: diag,
		histDiag: historyDiagnoses{state: make(map[int64]historyDiagState)},
		plans:    testPlans{state: make(map[string]historyDiagState)},
		cors:     CORSPolicy{any: true}}
	s.pipes = pipeline.NewManager(pipelineRunner{s: s})
	return s
}

// SetSignIn turns on "Login with OpsAPI". The API token keeps working.
func (s *Server) SetSignIn(a *opsauth.Auth) { s.signIn = a }

// ResumePendingOps resolves the operations a previous process left in flight
// (it was stopped mid-deploy, e.g. by a redeploy of this service). Each one is
// resumed as a regular async job, so the recovery is visible in the UI exactly
// like the operation it completes. Called once at start-up, before the server
// begins listening.
func (s *Server) ResumePendingOps(ctx context.Context) {
	ops, err := s.prom.PendingOps(ctx)
	if err != nil {
		s.log.Error("list pending operations failed; deploys interrupted by the previous restart will not be recovered", "err", err)
		return
	}
	for _, op := range ops {
		s.log.Info("recovering operation interrupted by a restart",
			"app", op.App, "ring", op.Ring, "action", op.Action, "version", op.Version, "started_at", op.StartedAt)
		s.jobs.runOn(ctx, s.opTimeout, op.App, op.Action, op.Ring, func(ctx context.Context) (promoter.Result, error) {
			return s.prom.ResumePendingOp(ctx, op)
		})
	}
}

// prodRing is the pipeline's last ring — the one the production password
// protects.
func prodRing() string {
	all := ring.All()
	return all[len(all)-1].Name
}

// checkProdPassword authorizes an operation that deploys to the production
// ring. It returns false (after writing a 403) when a production password is
// configured and the request's password does not match.
func (s *Server) checkProdPassword(w http.ResponseWriter, password string) bool {
	if s.prodPass == "" {
		return true
	}
	if subtle.ConstantTimeCompare([]byte(password), []byte(s.prodPass)) == 1 {
		return true
	}
	if password == "" {
		writeError(w, http.StatusForbidden, errors.New("production password required"))
	} else {
		writeError(w, http.StatusForbidden, errors.New("incorrect production password"))
	}
	return false
}

// opContext returns a context for a mutating operation that is DETACHED from the
// request lifecycle: a client disconnect or load-balancer idle-timeout must not
// abort an in-flight deploy or — critically — its auto-rollback. It keeps the
// request's values but drops its cancellation, and bounds the work with an
// explicit server-side timeout.
func (s *Server) opContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), s.opTimeout)
}

// Handler returns the fully-assembled HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Service liveness + build/version info — unauthenticated.
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /version", s.handleVersion)

	// Prometheus scrape endpoint — unauthenticated, like /healthz (scrapers
	// send no bearer token; restrict at the network layer if needed).
	mux.Handle("GET /metrics", metrics.Handler())

	// "Login with OpsAPI" — these are how a session starts, so unauthenticated.
	// /auth/session is always there: clients ask it which sign-in to offer.
	mux.HandleFunc("GET /auth/session", s.signIn.HandleSession)
	if s.signIn != nil {
		mux.HandleFunc("GET /auth/start", s.signIn.HandleStart)
		mux.HandleFunc("GET /auth/callback", s.signIn.HandleCallback)
		mux.HandleFunc("POST /auth/token", s.signIn.HandleToken)
		mux.HandleFunc("GET /auth/logout", s.signIn.HandleLogout)
	}

	// App-scoped REST API — authenticated.
	api := http.NewServeMux()
	api.HandleFunc("GET /api/apps", s.handleListApps)
	api.HandleFunc("GET /api/apps/{app}/rings", s.handleRings)
	api.HandleFunc("GET /api/apps/{app}/history", s.handleHistory)
	api.HandleFunc("GET /api/apps/{app}/versions", s.handleVersions)
	api.HandleFunc("GET /api/apps/{app}/jobs/{id}", s.handleGetJob)
	api.HandleFunc("POST /api/apps/{app}/jobs/{id}/diagnose", s.handleDiagnoseJob)
	api.HandleFunc("POST /api/apps/{app}/history/{id}/diagnose", s.handleDiagnoseHistory)
	api.HandleFunc("GET /api/apps/{app}/history/{id}/diagnose", s.handleGetHistoryDiagnosis)
	// Newest job per app — shared by every user, so one person's promotion is
	// visible on everyone's screen.
	api.HandleFunc("GET /api/jobs", s.handleListJobs)
	api.HandleFunc("POST /api/apps/{app}/seed", s.handleSeed)
	api.HandleFunc("POST /api/apps/{app}/promote", s.handlePromote)
	api.HandleFunc("POST /api/promote/batch", s.handleBatchPromote)
	api.HandleFunc("POST /api/promote/plan", s.handlePromotionPlan)
	api.HandleFunc("GET /api/promote/rollouts/{id}", s.handleGetRollout)
	api.HandleFunc("POST /api/apps/{app}/rollback", s.handleRollback)
	api.HandleFunc("POST /api/apps/{app}/rings/{ring}/restart", s.handleRestart)
	api.HandleFunc("PUT /api/apps/{app}/rings/{ring}/auto-promote", s.handleAutoPromote)
	api.HandleFunc("GET /api/apps/{app}/rings/{ring}/test-kit", s.handleTestKit)
	api.HandleFunc("POST /api/apps/{app}/rings/{ring}/test-kit/plan", s.handleTestPlan)
	// Promotion-policy gates: maintenance windows and QA/release sign-offs.
	api.HandleFunc("GET /api/apps/{app}/maintenance-windows", s.handleListWindows)
	api.HandleFunc("POST /api/apps/{app}/maintenance-windows", s.handleCreateWindow)
	api.HandleFunc("DELETE /api/apps/{app}/maintenance-windows/{id}", s.handleDeleteWindow)
	api.HandleFunc("GET /api/apps/{app}/signoffs", s.handleListSignoffs)
	api.HandleFunc("POST /api/apps/{app}/signoffs", s.handleCreateSignoff)
	api.HandleFunc("GET /api/apps/{app}/controls", s.handleAppControls)
	api.HandleFunc("POST /api/apps/{app}/controls/brief", s.handleControlsBrief)
	// Application groups — stored server-side, shared by all users.
	api.HandleFunc("GET /api/groups", s.handleListGroups)
	api.HandleFunc("POST /api/groups", s.handleCreateGroup)
	api.HandleFunc("PUT /api/groups/{id}", s.handleUpdateGroup)
	api.HandleFunc("DELETE /api/groups/{id}", s.handleDeleteGroup)
	// Dashboard topology — config-owned dependencies plus operator-defined
	// edges, with config edges optionally suppressed at runtime.
	api.HandleFunc("GET /api/topology", s.handleTopology)
	api.HandleFunc("POST /api/topology/edges", s.handleAddTopologyEdge)
	api.HandleFunc("DELETE /api/topology/edges", s.handleDeleteTopologyEdge)
	api.HandleFunc("POST /api/topology/edges/restore", s.handleRestoreTopologyEdge)
	// Audit ledger — append-only record of every mutating action, gate verdict
	// and override, with actor attribution and per-operation correlation ids.
	api.HandleFunc("GET /api/audit", s.handleAudit)
	// External QA agent — optional; inert when qa_agent is absent from config.
	api.HandleFunc("GET /api/qa", s.handleQAStatus)
	api.HandleFunc("POST /api/qa/reports", s.handleCreateQAReport)
	// Multi-app pipelines — config-defined stage DAGs (deploy, QA gate,
	// approval) run across several apps, with rerun-from-failed.
	api.HandleFunc("POST /api/security/scans", s.handleCreateSecurityScan)
	api.HandleFunc("GET /api/apps/{app}/security", s.handleAppSecurity)
	api.HandleFunc("GET /api/apps/{app}/security/evaluate", s.handleEvaluateSecurity)
	// The built-in secrets scanner (or GitHub/GitLab's, per secret_scanning).
	api.HandleFunc("POST /api/apps/{app}/security/secret-scan", s.handleSecretScan)
	api.HandleFunc("POST /api/apps/{app}/security/waivers", s.handleCreateSecurityWaiver)
	api.HandleFunc("DELETE /api/apps/{app}/security/waivers/{id}", s.handleDeleteSecurityWaiver)

	// The seven levels of DevOps + built-in observability (SRE).
	api.HandleFunc("GET /api/devops", s.handleDevOpsFleet)
	api.HandleFunc("GET /api/apps/{app}/devops", s.handleDevOps)
	api.HandleFunc("GET /api/apps/{app}/observability", s.handleObservability)
	// The AI crew: flight modes, reviews, learned blockers, fixer.
	api.HandleFunc("GET /api/apps/{app}/copilot", s.handleCopilot)
	api.HandleFunc("PUT /api/apps/{app}/flight-mode", s.handleFlightMode)
	api.HandleFunc("POST /api/apps/{app}/copilot/review", s.handleCrewReview)
	api.HandleFunc("POST /api/apps/{app}/blockers/{id}/fix", s.handleRequestFix)
	// Missions: standing goals the crew works toward (see promoter/missions.go).
	api.HandleFunc("GET /api/missions", s.handleMissionFleet)
	api.HandleFunc("GET /api/apps/{app}/missions", s.handleMissions)
	api.HandleFunc("POST /api/apps/{app}/missions", s.handleCreateMission)
	api.HandleFunc("POST /api/apps/{app}/missions/draft", s.handleDraftMission)
	api.HandleFunc("DELETE /api/apps/{app}/missions/{id}", s.handleDeleteMission)
	api.HandleFunc("POST /api/apps/{app}/missions/{id}/evaluate", s.handleEvaluateMission)
	api.HandleFunc("POST /api/apps/{app}/missions/{id}/suggest", s.handleSuggestMission)
	api.HandleFunc("POST /api/apps/{app}/missions/{id}/suggestions/{n}/dismiss", s.handleDismissSuggestion)

	api.HandleFunc("GET /api/pipelines", s.handleListPipelines)
	api.HandleFunc("POST /api/pipelines/{name}/runs", s.handleStartPipeline)
	api.HandleFunc("GET /api/pipelines/{name}/runs", s.handleListPipelineRuns)
	api.HandleFunc("GET /api/pipeline-runs/{id}", s.handleGetPipelineRun)
	api.HandleFunc("POST /api/pipeline-runs/{id}/stages/{stage}/approve", s.handleApprovePipelineStage)
	api.HandleFunc("POST /api/pipeline-runs/{id}/stages/{stage}/reject", s.handleRejectPipelineStage)
	api.HandleFunc("POST /api/pipeline-runs/{id}/cancel", s.handleCancelPipelineRun)
	api.HandleFunc("POST /api/pipeline-runs/{id}/rerun", s.handleRerunPipeline)
	mux.Handle("/api/", s.authenticate(api))

	// Web UI (single-page app) — served at the root.
	mux.Handle("/", s.ui)

	// metrics.HTTPMiddleware wraps the mux so it reads the matched route pattern
	// (set during ServeMux routing) for a bounded `route` label. logRequests
	// stays outermost so access logs cover the metrics endpoint too.
	return s.logRequests(s.withCORS(metrics.HTTPMiddleware(mux)))
}

// ---- middleware ----

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, status, err := s.identify(r)
		if err != nil {
			writeError(w, status, err)
			return
		}
		ctx := promoter.WithActor(r.Context(), promoter.Actor{Type: store.ActorHuman, Name: actor})
		ctx = promoter.WithCorrelationID(ctx, promoter.NewCorrelationID())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// identify returns who is calling, for the audit ledger, or the status and
// error to refuse the request with.
//
// A signed-in person is recorded under their OpsAPI email, which is proof.
// The shared API token proves nothing about who holds it, so there X-Actor is a
// self-declared name; absent means "anonymous". A header is used instead of a
// body field so old clients need no change and DisallowUnknownFields decoding
// stays intact. The value rides the request context; opContext's WithoutCancel
// preserves it into detached async jobs.
func (s *Server) identify(r *http.Request) (actor string, status int, err error) {
	const prefix = "Bearer "
	if h := r.Header.Get("Authorization"); h != "" {
		bearer, ok := strings.CutPrefix(h, prefix)
		if ok && subtle.ConstantTimeCompare([]byte(bearer), []byte(s.token)) == 1 {
			actor = strings.TrimSpace(r.Header.Get("X-Actor"))
			if len(actor) > maxActorLen {
				actor = actor[:maxActorLen]
			}
			if actor == "" {
				actor = "anonymous"
			}
			return actor, 0, nil
		}
		if email := s.signIn.VerifySession(bearer); ok && email != "" {
			return email, 0, nil
		}
		return "", http.StatusUnauthorized, errors.New("missing or invalid bearer token")
	}
	email := s.signIn.CookieSession(r)
	if email == "" {
		return "", http.StatusUnauthorized, errors.New("missing or invalid bearer token")
	}
	// Browsers attach the cookie by themselves, so make sure our own page asked.
	if err := s.signIn.CheckOrigin(r); err != nil {
		return "", http.StatusForbidden, errors.New("cross-origin request refused")
	}
	return email, 0, nil
}

// maxActorLen caps the self-declared X-Actor header before it is recorded.
const maxActorLen = 128

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.Info("http",
			"method", r.Method, "path", r.URL.Path,
			"status", rec.status, "duration_ms", time.Since(start).Milliseconds())
	})
}

// ---- handlers ----

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleVersion reports build metadata and when this instance started, which
// (with the immutable image) reflects when it was last deployed. The UI footer
// consumes this.
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    s.build.Version,
		"commit":     s.build.Commit,
		"built_at":   s.build.BuildTime,
		"started_at": s.startedAt.UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleListApps(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"apps": s.prom.Apps(),
		// Display titles per app (config display_name, falling back to the
		// name). Purely cosmetic: every API path still uses the app name.
		"titles": s.prom.AppTitles(),
		// Geographic pins from config `location`. Apps without a pin are omitted.
		"locations": s.prom.AppLocations(),
		"rings":     ring.All(),
		// Tells the UI to ask for the production password where needed.
		"prod_protected": s.prodPass != "",
		// Tells the UI to offer "Diagnose with AI" on failed jobs.
		"ai_enabled": s.diag != nil,
		// Tells the UI to offer "Suggest what to test" on deployed rings.
		"ai_test_plans": s.planner() != nil,
		// Tells the UI to show the QA agent status strip.
		"qa_enabled": s.prom.QAAgentEnabled(),
	})
}

func (s *Server) handleRings(w http.ResponseWriter, r *http.Request) {
	views, err := s.prom.Rings(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rings": views,
		// How a failed deploy of this app goes around (tries again).
		"go_around": s.prom.GoAroundPolicy(r.PathValue("app")),
	})
}

// goAroundTimeout is the job deadline for a seed or promote of app: the
// operation timeout, plus room for every go-around its policy allows, so the
// retries are not cut short by the first attempt's deadline.
func (s *Server) goAroundTimeout(app string) time.Duration {
	if s.opTimeout <= 0 {
		return s.opTimeout
	}
	return s.opTimeout + s.prom.GoAroundPolicy(app).Budget(s.opTimeout)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	hist, err := s.prom.History(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"history": hist})
}

// handleVersions lists the versions that exist in the app's source repository
// (branches/tags for github-deployed apps). supported=false tells the UI the
// deployer cannot enumerate versions, so it falls back to free-form input.
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	supported, versions, err := s.prom.Versions(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	if versions == nil {
		versions = []deployer.Version{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"supported": supported,
		"versions":  versions,
	})
}

func (s *Server) handleSeed(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ring     string `json:"ring"`
		Version  string `json:"version"`
		Password string `json:"password,omitempty"`
		// CRCode is the change-request code for a change-request-gated ring; the
		// universal demo code "test" is always accepted.
		CRCode string `json:"cr_code,omitempty"`
		SRCode string `json:"sr_code,omitempty"`
		// OverrideGrafana promotes past a Grafana no-go; OverrideReason says why
		// and is required with it.
		OverrideGrafana bool   `json:"override_grafana,omitempty"`
		OverrideAI      bool   `json:"override_ai,omitempty"`
		OverrideReason  string `json:"override_reason,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	app := r.PathValue("app")
	// Seeding straight into production needs the production password.
	if body.Ring == prodRing() && !s.checkProdPassword(w, body.Password) {
		return
	}
	// Promotion-policy gate inputs (change-request code, Grafana override) ride
	// the operation context so Seed and its pre-validation see the same values.
	gates := promoter.GateInputs{
		ChangeRequestCode:  body.CRCode,
		ServiceRequestCode: body.SRCode,
		OverrideGrafana:    body.OverrideGrafana,
		OverrideAI:         body.OverrideAI,
		OverrideReason:     body.OverrideReason,
	}
	gateCtx := promoter.WithGateInputs(r.Context(), gates)
	if wantsAsync(r) {
		// Reject precondition failures (unknown ring, missing version, closed
		// gate) on the request itself instead of spawning a doomed job — the UI
		// keeps its dialog open and shows the reason.
		if err := s.prom.ValidateSeed(gateCtx, app, body.Ring, body.Version); err != nil {
			writeError(w, statusForErr(err), err)
			return
		}
		job := s.jobs.runOn(gateCtx, s.goAroundTimeout(app), app, "seed", body.Ring, func(ctx context.Context) (promoter.Result, error) {
			return s.prom.Seed(ctx, app, body.Ring, body.Version)
		})
		writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job.id()})
		return
	}
	ctx, cancel := s.opContext(r)
	defer cancel()
	ctx = promoter.WithGateInputs(ctx, gates)
	res, err := s.prom.Seed(ctx, app, body.Ring, body.Version)
	writeResult(w, res, err)
}

func (s *Server) handlePromote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FromRing string `json:"from_ring"`
		Password string `json:"password,omitempty"`
		// CRCode is the change-request code for a change-request-gated target
		// ring; the universal demo code "test" is always accepted.
		CRCode string `json:"cr_code,omitempty"`
		SRCode string `json:"sr_code,omitempty"`
		// OverrideGrafana promotes past a Grafana no-go on the TARGET ring;
		// OverrideReason says why and is required with it.
		OverrideGrafana bool   `json:"override_grafana,omitempty"`
		OverrideAI      bool   `json:"override_ai,omitempty"`
		OverrideReason  string `json:"override_reason,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	app := r.PathValue("app")
	// Promoting INTO production needs the production password.
	if next, ok := ring.Next(body.FromRing); ok && next.Name == prodRing() &&
		!s.checkProdPassword(w, body.Password) {
		return
	}
	gates := promoter.GateInputs{
		ChangeRequestCode:  body.CRCode,
		ServiceRequestCode: body.SRCode,
		OverrideGrafana:    body.OverrideGrafana,
		OverrideAI:         body.OverrideAI,
		OverrideReason:     body.OverrideReason,
	}
	gateCtx := promoter.WithGateInputs(r.Context(), gates)
	if wantsAsync(r) {
		// Reject a gated promotion (closed window / missing sign-off / bad CR
		// code) before spawning a job so the UI can show why.
		if err := s.prom.ValidatePromote(gateCtx, app, body.FromRing); err != nil {
			writeError(w, statusForErr(err), err)
			return
		}
		target, _ := ring.Next(body.FromRing)
		job := s.jobs.runOn(gateCtx, s.goAroundTimeout(app), app, "promote", target.Name, func(ctx context.Context) (promoter.Result, error) {
			return s.prom.Promote(ctx, app, body.FromRing)
		})
		writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job.id()})
		return
	}
	ctx, cancel := s.opContext(r)
	defer cancel()
	ctx = promoter.WithGateInputs(ctx, gates)
	res, err := s.prom.Promote(ctx, app, body.FromRing)
	writeResult(w, res, err)
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ring string `json:"ring"`
	}
	if !decode(w, r, &body) {
		return
	}
	app := r.PathValue("app")
	if wantsAsync(r) {
		job := s.jobs.runOn(r.Context(), s.opTimeout, app, "rollback", body.Ring, func(ctx context.Context) (promoter.Result, error) {
			return s.prom.Rollback(ctx, app, body.Ring)
		})
		writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job.id()})
		return
	}
	ctx, cancel := s.opContext(r)
	defer cancel()
	res, err := s.prom.Rollback(ctx, app, body.Ring)
	writeResult(w, res, err)
}

// handleRestart restarts a ring's running instances on the version they
// already run (e.g. after a Secret rotation) and health-checks the ring. It is
// not a promotion, so no promotion-policy gate applies — but restarting
// production still needs the production password.
func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reason   string `json:"reason,omitempty"`
		Password string `json:"password,omitempty"`
		// Deployments optionally narrows the restart to these Deployment names
		// (DNS-1123 labels, at most 20); empty = every target of the ring.
		Deployments []string `json:"deployments,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	app, ringName := r.PathValue("app"), r.PathValue("ring")
	if ringName == prodRing() && !s.checkProdPassword(w, body.Password) {
		return
	}
	opts := promoter.RestartOptions{Reason: body.Reason, Deployments: body.Deployments}
	if wantsAsync(r) {
		// Reject precondition failures (unknown app/ring, nothing deployed,
		// restart unsupported, invalid deployments) on the request itself
		// instead of spawning a doomed job.
		if err := s.prom.ValidateRestart(r.Context(), app, ringName, body.Deployments); err != nil {
			writeError(w, statusForErr(err), err)
			return
		}
		job := s.jobs.runOn(r.Context(), s.opTimeout, app, "restart", ringName, func(ctx context.Context) (promoter.Result, error) {
			return s.prom.Restart(ctx, app, ringName, opts)
		})
		writeJSON(w, http.StatusAccepted, map[string]string{"job_id": job.id()})
		return
	}
	ctx, cancel := s.opContext(r)
	defer cancel()
	res, err := s.prom.Restart(ctx, app, ringName, opts)
	writeResult(w, res, err)
}

// handleAutoPromote flips a ring's auto-promote setting: when a version lands
// healthy in that ring, it is promoted onward automatically (the chain runs
// inside the seed/promote operation itself).
func (s *Server) handleAutoPromote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled  bool   `json:"enabled"`
		Password string `json:"password,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	app, ringName := r.PathValue("app"), r.PathValue("ring")
	// A config-declared ring is refused before anything else, so the caller is
	// told the setting is managed rather than being sent to fetch a password
	// that would not have helped.
	if s.prom.AutoPromoteOwnedByConfig(app, ringName) {
		writeError(w, http.StatusConflict,
			fmt.Errorf("%w: auto-promote for %s/%s is declared in config — change it there", promoter.ErrAutoPromoteConfigOwned, app, ringName))
		return
	}
	// Enabling the hands-free path INTO production needs the password too —
	// otherwise auto-promote would be a way around it. Disabling is always
	// allowed (it only makes things safer).
	if body.Enabled {
		if next, ok := ring.Next(ringName); ok && next.Name == prodRing() &&
			!s.checkProdPassword(w, body.Password) {
			return
		}
	}
	if err := s.prom.SetAutoPromote(r.Context(), app, ringName, body.Enabled); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"app": app, "ring": ringName, "auto_promote": body.Enabled,
	})
}

// ---- application groups ----

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.prom.Groups(r.Context())
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	if groups == nil {
		groups = []store.Group{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string   `json:"name"`
		Apps []string `json:"apps"`
	}
	if !decode(w, r, &body) {
		return
	}
	g, err := s.prom.CreateGroup(r.Context(), body.Name, body.Apps)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string   `json:"name"`
		Apps []string `json:"apps"`
	}
	if !decode(w, r, &body) {
		return
	}
	g, err := s.prom.UpdateGroup(r.Context(), r.PathValue("id"), body.Name, body.Apps)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	if err := s.prom.DeleteGroup(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ---- dashboard topology ----

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	view, err := s.prom.Topology(r.Context())
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	if view.Edges == nil {
		view.Edges = []promoter.TopologyEdgeView{}
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAddTopologyEdge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.prom.AddTopologyEdge(r.Context(), body.From, body.To); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"from": body.From, "to": body.To})
}

func (s *Server) handleDeleteTopologyEdge(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if err := s.prom.RemoveTopologyEdge(r.Context(), from, to); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleRestoreTopologyEdge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.prom.RestoreTopologyEdge(r.Context(), body.From, body.To); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restored"})
}

// ---- promotion-policy gates: maintenance windows ----

// handleListWindows returns an app's maintenance view: config-recurring
// windows, operator-created ad-hoc windows, the guarded rings and whether each
// is open right now.
func (s *Server) handleListWindows(w http.ResponseWriter, r *http.Request) {
	view, err := s.prom.MaintenanceWindows(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleCreateWindow opens an ad-hoc maintenance window. starts_at/ends_at are
// RFC3339 timestamps; an empty ring means "all guarded rings".
func (s *Server) handleCreateWindow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ring      string    `json:"ring"`
		StartsAt  time.Time `json:"starts_at"`
		EndsAt    time.Time `json:"ends_at"`
		Reason    string    `json:"reason"`
		CreatedBy string    `json:"created_by"`
	}
	if !decode(w, r, &body) {
		return
	}
	win, err := s.prom.CreateMaintenanceWindow(r.Context(), r.PathValue("app"),
		body.Ring, body.StartsAt, body.EndsAt, body.Reason, body.CreatedBy)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, win)
}

// handleDeleteWindow closes (deletes) an ad-hoc maintenance window.
func (s *Server) handleDeleteWindow(w http.ResponseWriter, r *http.Request) {
	if err := s.prom.DeleteMaintenanceWindow(r.Context(), r.PathValue("app"), r.PathValue("id")); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ---- promotion-policy gates: QA / release sign-offs ----

func (s *Server) handleListSignoffs(w http.ResponseWriter, r *http.Request) {
	list, err := s.prom.Signoffs(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	if list == nil {
		list = []store.Signoff{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"signoffs": list})
}

// handleCreateSignoff records a QA/release Go-No-Go decision for one exact
// (ring, version). A release engineer must be named.
func (s *Server) handleCreateSignoff(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ring     string `json:"ring"`
		Version  string `json:"version"`
		Decision string `json:"decision"`
		Engineer string `json:"engineer"`
		QAStatus string `json:"qa_status"`
		Note     string `json:"note"`
	}
	if !decode(w, r, &body) {
		return
	}
	so, err := s.prom.RecordSignoff(r.Context(), r.PathValue("app"),
		body.Ring, body.Version, body.Decision, body.Engineer, body.QAStatus, body.Note)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, so)
}

// handleListJobs returns the newest job of every application. Every browser
// polls this, so a promotion started on one screen shows on all of them.
func (s *Server) handleListJobs(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"jobs": s.jobs.latestPerApp()})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobs.get(r.PathValue("id"))
	if !ok || job.snapshot().App != r.PathValue("app") {
		writeError(w, http.StatusNotFound, errors.New("job not found"))
		return
	}
	writeJSON(w, http.StatusOK, job.snapshot())
}

// wantsAsync reports whether the caller requested async (job-based) execution.
func wantsAsync(r *http.Request) bool {
	v := r.URL.Query().Get("async")
	return v == "1" || v == "true"
}

// ---- helpers ----

// writeResult maps a promoter outcome to an HTTP response: 4xx for precondition
// errors, 422 when the operation ran but did not succeed, 200 on success.
func writeResult(w http.ResponseWriter, res promoter.Result, err error) {
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	if !res.Success {
		writeJSON(w, http.StatusUnprocessableEntity, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func statusForErr(err error) int {
	switch {
	case errors.Is(err, promoter.ErrAppNotFound), errors.Is(err, promoter.ErrRingNotConfigured):
		return http.StatusNotFound
	case errors.Is(err, promoter.ErrGroupNotFound), errors.Is(err, store.ErrNotFound),
		errors.Is(err, promoter.ErrWindowNotFound), errors.Is(err, promoter.ErrEdgeNotFound),
		errors.Is(err, promoter.ErrBlockerNotFound), errors.Is(err, promoter.ErrMissionNotFound),
		errors.Is(err, promoter.ErrNoSuggestion):
		return http.StatusNotFound
	case errors.Is(err, promoter.ErrNoNextRing), errors.Is(err, promoter.ErrEmptyVersion),
		errors.Is(err, promoter.ErrVersionNotFound), errors.Is(err, promoter.ErrEmptyGroupName),
		errors.Is(err, promoter.ErrUnknownApp),
		errors.Is(err, promoter.ErrSelfDependency), errors.Is(err, promoter.ErrEmptyEdge),
		errors.Is(err, promoter.ErrChangeRequestRequired), errors.Is(err, promoter.ErrChangeRequestInvalid),
		errors.Is(err, promoter.ErrGrafanaOverrideReason), errors.Is(err, promoter.ErrInvalidDeployments),
		errors.Is(err, promoter.ErrInvalidWindow), errors.Is(err, promoter.ErrInvalidSignoff),
		errors.Is(err, promoter.ErrAIOverrideReason), errors.Is(err, promoter.ErrInvalidFlightMode),
		errors.Is(err, promoter.ErrNoFixer), errors.Is(err, promoter.ErrInvalidMission):
		return http.StatusBadRequest
	case errors.Is(err, promoter.ErrNothingToPromote), errors.Is(err, promoter.ErrNothingToRollback),
		errors.Is(err, promoter.ErrNothingToRestart), errors.Is(err, promoter.ErrRestartUnsupported),
		errors.Is(err, promoter.ErrMaintenanceWindowClosed), errors.Is(err, promoter.ErrSignoffRequired),
		errors.Is(err, promoter.ErrSignoffNoGo), errors.Is(err, promoter.ErrGrafanaNoGo),
		errors.Is(err, promoter.ErrSecurityNoGo), errors.Is(err, promoter.ErrSecurityScanMissing),
		errors.Is(err, promoter.ErrCustomGate), errors.Is(err, promoter.ErrErrorBudgetExhausted),
		errors.Is(err, promoter.ErrAICheckpoint), errors.Is(err, promoter.ErrMissionReadOnly),
		errors.Is(err, promoter.ErrAutoPromoteConfigOwned), errors.Is(err, promoter.ErrNoVersion):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("invalid JSON body: "+err.Error()))
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
