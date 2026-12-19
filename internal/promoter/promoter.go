// Package promoter implements the ring-promotion rules that tie together the
// store, deployer and health checker. It is the heart of the service and is the
// primary unit under test.
//
// Rules enforced here:
//   - Promote one ring at a time; never skip a ring (order comes from package ring).
//   - The source ring must be healthy before promoting.
//   - After deploying to the target ring, run a health check with configurable retries.
//     Rings that configure a version source (health_version_field / _header) also
//     require the endpoint to REPORT the deployed version — a stale old version
//     answering "200 OK" fails the check.
//   - If it still fails, automatically roll the target ring back to its previous version.
//   - Record every seed / promote / rollback / restart in history.
package promoter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/example/ring-promoter/internal/changerequest"
	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/deployer"
	"github.com/example/ring-promoter/internal/grafana"
	"github.com/example/ring-promoter/internal/health"
	"github.com/example/ring-promoter/internal/metrics"
	"github.com/example/ring-promoter/internal/observe"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
)

// Precondition errors. The API layer maps these to 4xx responses; every other
// (attempted-but-failed) outcome is reported in a Result with Success=false.
var (
	ErrAppNotFound       = errors.New("application not found")
	ErrRingNotConfigured = errors.New("ring not configured for application")
	ErrNoNextRing        = errors.New("no next ring: already at the last ring")
	// ErrAutoPromoteConfigOwned rejects an API toggle for a ring whose
	// auto-promote is declared in config: config is authoritative there, so the
	// write would only be undone by the next reconcile.
	ErrAutoPromoteConfigOwned = errors.New("auto-promote is managed by config")
	ErrEmptyVersion           = errors.New("version must not be empty")
	ErrNothingToPromote       = errors.New("source ring has no version to promote")
	ErrNothingToRollback      = errors.New("ring has no previous version to roll back to")
	// ErrNothingToRestart rejects a restart of a ring that has never been
	// deployed (no current version): there is nothing running to restart.
	ErrNothingToRestart = errors.New("ring has no current version to restart")
	// ErrRestartUnsupported rejects a restart the app's deployer cannot perform
	// in place (github_actions, or k8sjob without restart_args).
	ErrRestartUnsupported = deployer.ErrRestartUnsupported
	// ErrInvalidDeployments rejects a restart's Deployment list (bad name, too
	// many, or — kubectl — not a configured target of the ring).
	ErrInvalidDeployments = deployer.ErrInvalidDeployments
	// ErrVersionNotFound rejects a seed whose version does not exist in the
	// application's source repository (only checked for deployers that can
	// verify it — see deployer.VersionSource).
	ErrVersionNotFound = deployer.ErrVersionNotFound
)

// Result describes the outcome of a seed / promote / rollback / restart
// operation.
type Result struct {
	App        string          `json:"app"`
	Action     string          `json:"action"`
	Ring       string          `json:"ring"`                // the affected (target) ring
	FromRing   string          `json:"from_ring,omitempty"` // promote source ring
	Version    string          `json:"version"`             // version acted upon
	Success    bool            `json:"success"`             // deploy + health succeeded
	RolledBack bool            `json:"rolled_back,omitempty"`
	Message    string          `json:"message"`
	State      store.RingState `json:"state"`
}

// RingView is the read model for one ring of an application (for GET .../rings).
type RingView struct {
	Ring            ring.Ring `json:"ring"`
	Configured      bool      `json:"configured"`
	CurrentVersion  string    `json:"current_version"`
	PreviousVersion string    `json:"previous_version"`
	LiveVersion     string    `json:"live_version"`
	Healthy         bool      `json:"healthy"`      // last stored health
	LiveHealthy     bool      `json:"live_healthy"` // fresh check at read time
	LiveHealthError string    `json:"live_health_error,omitempty"`
	LatencyMs       *int64    `json:"latency_ms,omitempty"`
	// TTFBms is time-to-first-byte of the live health check, when the
	// transport reported it. Distinct from LatencyMs (full request duration).
	TTFBms      *int64 `json:"ttfb_ms,omitempty"`
	AutoPromote bool   `json:"auto_promote"` // continue onward automatically
	// AutoPromoteManaged reports that config owns this ring's auto-promote
	// switch, so the API toggle returns 409 and the UI must render its control
	// disabled rather than offer one that cannot work.
	AutoPromoteManaged bool      `json:"auto_promote_managed"`
	UpdatedAt          time.Time `json:"updated_at"`
	CanPromoteFrom     bool      `json:"can_promote_from"`
	// Gates describes the promotion-policy gates that guard entering THIS ring,
	// so the UI can prompt for a change-request code / show window & sign-off
	// status before a promotion. Empty when the app has no policy.
	Gates RingGates `json:"gates"`
	// Links are where to test the current version: config links, the health
	// host, and what its deploy produced (see TestKit). Empty when nothing is
	// deployed.
	Links []store.TestLink `json:"links"`
	// HasTestPlan reports a stored AI test plan for the current version.
	HasTestPlan bool `json:"has_test_plan"`
}

// RingGates reports which promotion-policy gates guard deploying into a ring,
// plus the live status of the version-independent maintenance-window gate.
type RingGates struct {
	// MaintenanceWindow, QASignoff, ChangeRequest report whether each gate
	// guards promotions/seeds INTO this ring.
	MaintenanceWindow bool `json:"maintenance_window"`
	QASignoff         bool `json:"qa_signoff"`
	ChangeRequest     bool `json:"change_request"`
	// ChangeRequestProvider is the CR validation backend (e.g. "jira"), set when
	// ChangeRequest is true — purely informational for the UI.
	ChangeRequestProvider string `json:"change_request_provider,omitempty"`
	// MaintenanceWindowOpen is whether a window is currently open for this ring
	// (only meaningful when MaintenanceWindow is true).
	MaintenanceWindowOpen bool `json:"maintenance_window_open"`
	// Grafana reports whether a Grafana dashboard gates entering this ring, and
	// (when it does) its current verdict — the value the UI draws between the
	// ring cards.
	Grafana bool `json:"grafana"`
	// GrafanaStatus is the live verdict, present only when Grafana is true.
	GrafanaStatus *grafana.Result `json:"grafana_status,omitempty"`
	// Custom is config-only: names of extra gates guarding this ring. Ticket
	// backends are NOT queried here — Rings() polls often and must not live-call
	// JIRA/OPSAPI.
	Custom []CustomGateInfo `json:"custom_gates,omitempty"`
}

// CustomGateInfo is the UI-facing identity of one operator-named extra gate.
type CustomGateInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

// ringGates computes the gate requirements/status for one ring of an app.
func (p *Promoter) ringGates(ctx context.Context, app, ringName string) RingGates {
	pol := p.policy(app)
	if pol == nil {
		return RingGates{}
	}
	g := RingGates{
		MaintenanceWindow: pol.MaintenanceWindow.Guards(ringName),
		QASignoff:         pol.QASignoff.Guards(ringName),
		ChangeRequest:     pol.ChangeRequest.Guards(ringName),
		Grafana:           pol.Grafana.Guards(ringName),
	}
	if g.ChangeRequest {
		g.ChangeRequestProvider = pol.ChangeRequest.ProviderKind()
	}
	if g.MaintenanceWindow {
		if open, err := p.maintenanceOpenAt(ctx, app, ringName, p.now()); err == nil {
			g.MaintenanceWindowOpen = open
		}
	}
	if g.Grafana {
		res := p.grafanaVerdict(ctx, app, ringName)
		g.GrafanaStatus = &res
	}
	for _, cg := range pol.CustomGates {
		if cg.Guards(ringName) {
			g.Custom = append(g.Custom, CustomGateInfo{
				Name: cg.Name, Label: cg.LabelOr(), Kind: cg.KindOr(),
			})
		}
	}
	return g
}

// Promoter orchestrates deployments across rings for all configured apps.
type Promoter struct {
	cfg   *config.Config
	store store.Store
	// deployers holds a per-application deployer; apps absent from the map use
	// defaultDeployer. This lets one control plane manage Kubernetes apps and
	// VM/CI-deployed apps (e.g. wslproxy) side by side.
	deployers       map[string]deployer.Deployer
	defaultDeployer deployer.Deployer
	checker         health.Checker
	log             *slog.Logger
	retryCount      int
	retryDelay      time.Duration
	// crValidators holds a per-application change-request validator, installed
	// via SetChangeRequestValidators. Apps absent from the map fall back to a
	// demo-only validator (see validateChangeRequest).
	crValidators map[string]changerequest.Validator
	// now returns the current time; overridable in tests so maintenance-window
	// gates are deterministic.
	now func() time.Time
	// recoveryPoll is how often ResumePendingOp re-probes a ring while waiting
	// for an interrupted deploy to land; overridable in tests.
	recoveryPoll time.Duration
	// grafanaGateState caches Grafana go/no-go verdicts and the per-app clients
	// that fetch them (see grafana_gate.go).
	grafanaGateState
	// customInspectors are optional test/live ticket lookups keyed app/gate.
	customMu         sync.Mutex
	customInspectors map[string]changerequest.Inspector
	rolloutMu        sync.Mutex
	pendingRollout   map[string]*config.GradualRollout
	// obs is the built-in prober's sample store (nil = observability off);
	// obsInterval is its probe interval, the time one sample stands for.
	obs         *observe.Store
	obsInterval time.Duration
	// crewState is the AI crew, runtime flight modes, review cache and
	// fixer results (see copilot.go).
	crewState
	// missionsState holds each mission's measurements and crew advice (see
	// missions.go).
	missionsState
	// OnMission, when set, is called after each mission measurement
	// (Prometheus gauges).
	OnMission func(app, id string, value *float64, status string)
}

// New constructs a Promoter. deployers maps an application name to its deployer;
// apps not present fall back to defaultDeployer.
func New(cfg *config.Config, st store.Store, deployers map[string]deployer.Deployer, defaultDeployer deployer.Deployer, chk health.Checker, log *slog.Logger) *Promoter {
	if log == nil {
		log = slog.Default()
	}
	return &Promoter{
		cfg:             cfg,
		store:           st,
		deployers:       deployers,
		defaultDeployer: defaultDeployer,
		checker:         chk,
		log:             log,
		retryCount:      cfg.Retry.RetryCount(),
		retryDelay:      cfg.Retry.RetryDelay(),
		now:             time.Now,
		recoveryPoll:    15 * time.Second,
	}
}

// deployerFor returns the deployer for an application.
func (p *Promoter) deployerFor(app string) deployer.Deployer {
	if d, ok := p.deployers[app]; ok && d != nil {
		return d
	}
	return p.defaultDeployer
}

// Apps returns the configured application names.
func (p *Promoter) Apps() []string {
	names := make([]string, 0, len(p.cfg.Apps))
	for _, a := range p.cfg.Apps {
		names = append(names, a.Name)
	}
	return names
}

// AppTitles maps each app name to its display title (config display_name,
// falling back to the name). The UI shows titles; API paths and stored state
// keep using the name.
func (p *Promoter) AppTitles() map[string]string {
	titles := make(map[string]string, len(p.cfg.Apps))
	for _, a := range p.cfg.Apps {
		if a.DisplayName != "" {
			titles[a.Name] = a.DisplayName
		} else {
			titles[a.Name] = a.Name
		}
	}
	return titles
}

// AppLocations maps each app that declared a geographic pin in config to that
// pin. Apps without a location are omitted so existing clients treat them as
// unplaced.
func (p *Promoter) AppLocations() map[string]config.AppLocation {
	out := make(map[string]config.AppLocation)
	for _, a := range p.cfg.Apps {
		if a.Location != nil {
			out[a.Name] = *a.Location
		}
	}
	return out
}

// History returns an application's history, newest first.
func (p *Promoter) History(ctx context.Context, app string) ([]store.HistoryEntry, error) {
	if _, ok := p.cfg.App(app); !ok {
		return nil, ErrAppNotFound
	}
	return p.store.ListHistory(ctx, app)
}

// HistoryEntry returns one history entry of an application.
func (p *Promoter) HistoryEntry(ctx context.Context, app string, id int64) (store.HistoryEntry, error) {
	if _, ok := p.cfg.App(app); !ok {
		return store.HistoryEntry{}, ErrAppNotFound
	}
	return p.store.GetHistoryEntry(ctx, app, id)
}

// SetHistoryDiagnosis stores the AI diagnosis for a history entry.
func (p *Promoter) SetHistoryDiagnosis(ctx context.Context, id int64, diagnosis string) error {
	return p.store.SetHistoryDiagnosis(ctx, id, diagnosis)
}

// Rings returns the read model for every ring of an application, including a
// fresh (live) health check and live version where available.
func (p *Promoter) Rings(ctx context.Context, app string) ([]RingView, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return nil, ErrAppNotFound
	}

	all := ring.All()
	views := make([]RingView, len(all))
	var wg sync.WaitGroup

	for i, r := range all {
		rc, configured := ac.Rings[r.Name]
		v := RingView{Ring: r, Configured: configured, AutoPromoteManaged: rc.AutoPromoteOwnedByConfig()}
		if st, err := p.store.GetRingState(ctx, app, r.Name); err == nil {
			v.CurrentVersion = st.CurrentVersion
			v.PreviousVersion = st.PreviousVersion
			v.Healthy = st.Healthy
			v.AutoPromote = st.AutoPromote
			v.UpdatedAt = st.UpdatedAt
		}
		v.Links = []store.TestLink{}
		if configured && v.CurrentVersion != "" {
			kit, err := p.store.GetTestKit(ctx, app, r.Name, v.CurrentVersion)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				p.log.Warn("load test kit", "err", err, "app", app, "ring", r.Name)
			}
			v.Links = ringLinks(ac, r.Name, rc, v.CurrentVersion, kit.Links)
			v.HasTestPlan = kit.Plan != nil
		}
		// Promotable only when the NEXT ring is configured for THIS app — a
		// single-ring app (e.g. a TestFlight-only iOS app) has nowhere to go.
		next, hasNext := ring.Next(r.Name)
		if hasNext {
			_, hasNext = ac.Rings[next.Name]
		}
		v.CanPromoteFrom = configured && hasNext && v.CurrentVersion != ""
		v.Gates = p.ringGates(ctx, app, r.Name)
		views[i] = v

		if !configured {
			continue
		}
		wg.Add(1)
		go func(idx int, rc config.RingConfig, tgt deployer.Target) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			// Status-only probe: the dashboard shows live vs stored version
			// side by side, so the read model does not fold a mismatch into
			// "unhealthy". No URL = nothing to probe; report healthy and let
			// the stored deploy outcome speak.
			if rc.HealthURL == "" {
				views[idx].LiveHealthy = true
			} else if timing, err := health.CheckTimed(p.checker, cctx, probe(rc, "")); err != nil {
				applyTiming(&views[idx], timing)
				views[idx].LiveHealthy = false
				views[idx].LiveHealthError = err.Error()
			} else {
				applyTiming(&views[idx], timing)
				views[idx].LiveHealthy = true
			}
			if lv, ok := p.deployerFor(app).(deployer.LiveVersioner); ok {
				if ver, err := lv.LiveVersion(cctx, tgt); err == nil {
					views[idx].LiveVersion = ver
				}
			}
		}(i, rc, p.target(app, r.Name, rc))
	}
	wg.Wait()
	return views, nil
}

func applyTiming(v *RingView, timing health.Timing) {
	if timing.Latency > 0 {
		ms := timing.Latency.Milliseconds()
		v.LatencyMs = &ms
	}
	if timing.TTFB > 0 {
		ms := timing.TTFB.Milliseconds()
		v.TTFBms = &ms
	}
}

// Versions returns the deployable versions known to the application's source
// repository. supported is false when the app's deployer cannot enumerate
// versions (the UI then falls back to free-form input).
func (p *Promoter) Versions(ctx context.Context, app string) (supported bool, versions []deployer.Version, err error) {
	if _, ok := p.cfg.App(app); !ok {
		return false, nil, ErrAppNotFound
	}
	vs, ok := p.deployerFor(app).(deployer.VersionSource)
	if !ok {
		return false, nil, nil
	}
	versions, err = vs.ListVersions(ctx)
	return true, versions, err
}

// ValidateSeed checks a seed's preconditions without performing it: the ring
// must be configured and the effective (possibly ring-pinned) version must
// exist in the source repository when the deployer can verify that. The API
// layer calls it before accepting an async seed so a bad version is rejected
// with a 4xx instead of spawning a doomed job.
func (p *Promoter) ValidateSeed(ctx context.Context, app, ringName, version string) error {
	if version == "" {
		return ErrEmptyVersion
	}
	rc, err := p.ringConfig(app, ringName)
	if err != nil {
		return err
	}
	effective := deployVersion(rc, version)
	if err := p.validateVersion(ctx, app, effective); err != nil {
		return err
	}
	// Reject a gated seed (closed window / missing sign-off / bad CR code) here
	// too, so the async path fails on the request instead of spawning a doomed
	// job. Gate inputs ride the context (see WithGateInputs).
	return p.evaluateGates(withValidateOnly(ctx), app, ringName, effective, gateInputsFrom(ctx))
}

// validateVersion rejects a version that does not exist in the app's source
// repository — before anything is dispatched or recorded. Apps whose deployer
// cannot verify versions (no deployer.VersionSource) always pass.
func (p *Promoter) validateVersion(ctx context.Context, app, version string) error {
	vs, ok := p.deployerFor(app).(deployer.VersionSource)
	if !ok {
		return nil
	}
	if verr := vs.ValidateVersion(ctx, version); verr != nil {
		if errors.Is(verr, deployer.ErrVersionNotFound) {
			return verr
		}
		return fmt.Errorf("verify version %q: %w", version, verr)
	}
	return nil
}

// seedOnce is one attempt of Seed: it sets an initial version for one ring,
// deploys it and health-checks it. It does not roll back on failure (there is no baseline to return to).
func (p *Promoter) seedOnce(ctx context.Context, app, ringName, version string) (outcome Result, outErr error) {
	start := time.Now()
	defer func() {
		metrics.ObservePromotion(app, ringName, metrics.ActionSeed, outcome.Success, time.Since(start).Seconds())
		if outcome.Success && outErr == nil {
			p.scanSecretsOnSeed(app, outcome.Version)
		}
	}()
	if version == "" {
		return Result{}, ErrEmptyVersion
	}
	rc, err := p.ringConfig(app, ringName)
	if err != nil {
		return Result{}, err
	}
	// A ring may pin a deploy ref (e.g. acc -> release); if so it deploys that
	// ref regardless of the requested version. After a healthy deploy the
	// recorded version is upgraded to what the endpoint reports it is running.
	version = deployVersion(rc, version)

	// Checked on the effective (pinned) version, since that is what deploys.
	if err := p.validateVersion(ctx, app, version); err != nil {
		return Result{}, err
	}

	// Promotion-policy gates (maintenance window / sign-off / change request)
	// for seeding directly into a gated ring — before any deploy, so a closed
	// gate leaves state untouched. The version gated on is the effective
	// (deployed) one. Gate inputs (e.g. the change-request code) ride the
	// operation context.
	if err := p.evaluateGates(ctx, app, ringName, version, gateInputsFrom(ctx)); err != nil {
		return Result{}, err
	}
	ctx = p.withPendingRollout(ctx, app, ringName)

	unlock, err := p.store.Lock(ctx, "app:"+app)
	if err != nil {
		return Result{}, fmt.Errorf("lock application: %w", err)
	}
	defer unlock()

	rep := reporterFrom(ctx)
	tgt := p.target(app, ringName, rc)
	prev := p.currentVersion(ctx, app, ringName)
	res := Result{App: app, Action: store.ActionSeed, Ring: ringName, Version: version}

	// Write-ahead journal: if this process dies mid-deploy (e.g. the service is
	// redeployed while a seed is in flight), the next start-up finds this record
	// and recovers the outcome instead of silently losing it.
	opID := p.journalStart(ctx, store.PendingOp{
		App: app, Ring: ringName, Action: store.ActionSeed, Version: version, PrevVersion: prev,
	})
	defer p.journalEnd(opID)

	rep.StartStep("deploy", fmt.Sprintf("Deploy %s to %s", version, ringName))
	kit, err := p.deployCollecting(ctx, func(ctx context.Context) error {
		return p.deployerFor(app).Deploy(ctx, tgt, version)
	})
	if err != nil {
		// The deploy never happened, so leave the stored state untouched.
		res.Message = "deploy failed: " + err.Error()
		rep.FinishStep(StepFailed, res.Message)
		res.State, _ = p.store.GetRingState(ctx, app, ringName)
		p.record(ctx, app, ringName, store.ActionSeed, prev, version, store.ResultFailure, res.Message)
		return res, nil
	}
	rep.FinishStep(StepSuccess, "image set to "+version)

	// A pinned ring's concrete version is decided by its pipeline, so the
	// health check cannot demand one up front (want="") — it is read back from
	// the endpoint after the check passes.
	want := version
	if rc.Ref != "" {
		want = ""
	}
	rep.StartStep("health", healthStepTitle(ringName, rc, want))
	healthErr := p.checkWithRetries(ctx, probe(rc, want))
	healthy := healthErr == nil
	if healthy {
		rep.FinishStep(StepSuccess, healthOKMsg(rc, want))
		if rc.Ref != "" {
			version = p.runningVersion(ctx, rc, version)
			res.Version = version
		}
	}
	res.State = p.saveState(ctx, app, ringName, prev, version, healthy)
	res.Success = healthy
	if healthy {
		res.Message = fmt.Sprintf("seeded %s and healthy", version)
		p.record(ctx, app, ringName, store.ActionSeed, prev, version, store.ResultSuccess, res.Message)
		p.saveTestKit(ctx, app, ringName, version, kit)
		// The seed's outcome is recorded: clear its journal entry now so a crash
		// during the auto-promote chain below cannot replay the seed (each hop of
		// the chain journals itself).
		p.journalEnd(opID)
		// The seeded ring may have auto-promote enabled: continue onward.
		return p.autoChain(ctx, app, res)
	}
	rep.FinishStep(StepFailed, healthErr.Error())
	res.Message = "seeded but health check failed: " + healthErr.Error()
	p.record(ctx, app, ringName, store.ActionSeed, prev, version, store.ResultFailure, res.Message)
	return res, nil
}

// AutoPromoteOwnedByConfig reports whether config declares this ring's
// auto-promote setting. When it does, config is authoritative: the value is
// reconciled at start-up and the API toggle is refused.
func (p *Promoter) AutoPromoteOwnedByConfig(app, ringName string) bool {
	rc, err := p.ringConfig(app, ringName)
	if err != nil {
		return false
	}
	return rc.AutoPromoteOwnedByConfig()
}

// ReconcileAutoPromote applies every config-declared auto-promote value onto
// stored state. Rings whose config omits the field are left untouched — their
// setting stays runtime-only, exactly as before this field existed.
//
// It runs at start-up (and would run again on a config reload), not only when a
// ring row is first created: a ring switched on out-of-band must be switched
// back, and that correction logged. Unchanged values write nothing and log
// nothing, so a restart with unchanged config is silent.
func (p *Promoter) ReconcileAutoPromote(ctx context.Context) error {
	for _, a := range p.cfg.Apps {
		for rname, rc := range a.Rings {
			if !rc.AutoPromoteOwnedByConfig() {
				continue
			}
			want := *rc.AutoPromote
			// No stored row yet (a ring never deployed) means auto-promote is
			// off, so only `want == true` has anything to do — SetAutoPromote
			// creates the row. Anything else is a real read error.
			have := false
			switch st, err := p.store.GetRingState(ctx, a.Name, rname); {
			case err == nil:
				have = st.AutoPromote
			case errors.Is(err, store.ErrNotFound):
			default:
				return fmt.Errorf("reconcile auto-promote %s/%s: %w", a.Name, rname, err)
			}
			if have == want {
				continue
			}
			if err := p.store.SetAutoPromote(ctx, a.Name, rname, want); err != nil {
				return fmt.Errorf("reconcile auto-promote %s/%s: %w", a.Name, rname, err)
			}
			p.log.Info("auto-promote reconciled from config",
				"app", a.Name, "ring", rname, "was", have, "now", want)
		}
	}
	return nil
}

// SetAutoPromote stores the auto-promote setting for one ring of an app.
// Enabling requires a next ring (configured for this app) to promote into.
// It refuses a ring whose auto-promote is declared in config — there, config is
// the owner and an API write would just be undone by the next reconcile.
func (p *Promoter) SetAutoPromote(ctx context.Context, app, ringName string, enabled bool) error {
	rc, err := p.ringConfig(app, ringName)
	if err != nil {
		return err
	}
	if rc.AutoPromoteOwnedByConfig() {
		return fmt.Errorf("%w: auto-promote for %s/%s is declared in config (auto_promote: %t) — change it there", ErrAutoPromoteConfigOwned, app, ringName, *rc.AutoPromote)
	}
	if enabled {
		next, ok := ring.Next(ringName)
		if !ok {
			return ErrNoNextRing
		}
		if _, err := p.ringConfig(app, next.Name); err != nil {
			return fmt.Errorf("target %s: %w", next.Name, err)
		}
	}
	if err := p.store.SetAutoPromote(ctx, app, ringName, enabled); err != nil {
		return err
	}
	p.audit(ctx, store.AuditEvent{
		App: app, Ring: ringName, Category: store.AuditConfig, Action: "auto_promote.set",
		Detail: auditDetail(map[string]string{"enabled": fmt.Sprintf("%t", enabled)}),
	})
	return nil
}

// autoChain continues promoting from res.Ring while that ring has auto-promote
// enabled and a configured next ring — so int → test can carry on to acc (and
// further) without extra clicks, and stops before any ring whose switch is
// off. Caller must hold the application lock. A failed hop ends the chain with
// that hop's (unsuccessful) result; the chain never returns a hard error once
// the first promotion has succeeded.
func (p *Promoter) autoChain(ctx context.Context, app string, res Result) (Result, error) {
	rep := reporterFrom(ctx)
	for res.Success {
		st, err := p.store.GetRingState(ctx, app, res.Ring)
		autopilot := p.autopilotContinues(app, res.Ring)
		if err != nil || (!st.AutoPromote && !autopilot) {
			return res, nil
		}
		next, ok := ring.Next(res.Ring)
		if !ok {
			return res, nil
		}
		if _, err := p.ringConfig(app, next.Name); err != nil {
			return res, nil // pipeline ends here for this app
		}
		rep.StartStep("auto-promote", fmt.Sprintf("Auto-promote: %s → %s", res.Ring, next.Name))
		if st.AutoPromote {
			rep.FinishStep(StepSuccess, "auto-promote is on for "+res.Ring)
		} else {
			rep.FinishStep(StepSuccess, "autopilot: the AI crew carries the version onward while it says go")
		}
		p.log.Info("auto-promote", "app", app, "from", res.Ring, "to", next.Name)

		hop, err := p.promoteHop(ctx, app, res.Ring)
		if err != nil {
			// Precondition error mid-chain; what already succeeded stands.
			res.Message += fmt.Sprintf("; auto-promote to %s aborted: %v", next.Name, err)
			return res, nil
		}
		res = hop
	}
	return res, nil
}

// promoteOnce is one attempt of Promote: it copies the source ring's current
// version to the next ring, then
// health-checks the target and auto-rolls-back on failure. If the target ring
// has auto-promote enabled, the promotion continues ring by ring — in the same
// operation, under the same application lock — until a ring with the setting
// off, the end of the pipeline, or a failure.
func (p *Promoter) promoteOnce(ctx context.Context, app, fromRing string) (outcome Result, outErr error) {
	start := time.Now()
	// ring resolves lazily from the result — the target ring isn't known until
	// the source ring is read; falls back to "unknown" on an early failure.
	defer func() {
		metrics.ObservePromotion(app, outcome.Ring, metrics.ActionPromote, outcome.Success, time.Since(start).Seconds())
	}()
	unlock, err := p.store.Lock(ctx, "app:"+app)
	if err != nil {
		return Result{}, fmt.Errorf("lock application: %w", err)
	}
	defer unlock()

	res, err := p.promoteHop(ctx, app, fromRing)
	if err != nil || !res.Success {
		return res, err
	}
	return p.autoChain(ctx, app, res)
}

// promoteHop performs one source→next promotion. The caller must hold the
// application lock.
func (p *Promoter) promoteHop(ctx context.Context, app, fromRing string) (Result, error) {
	srcRC, err := p.ringConfig(app, fromRing)
	if err != nil {
		return Result{}, err
	}
	nextRing, ok := ring.Next(fromRing)
	if !ok {
		return Result{}, ErrNoNextRing
	}
	dstRC, err := p.ringConfig(app, nextRing.Name)
	if err != nil {
		return Result{}, fmt.Errorf("target %s: %w", nextRing.Name, err)
	}

	rep := reporterFrom(ctx)
	res := Result{App: app, Action: store.ActionPromote, Ring: nextRing.Name, FromRing: fromRing}

	// Source must have a version to promote.
	srcState, err := p.store.GetRingState(ctx, app, fromRing)
	if err != nil || srcState.CurrentVersion == "" {
		return Result{}, ErrNothingToPromote
	}
	version := srcState.CurrentVersion
	res.Version = version

	// Promotion-policy gates for entering the target ring: an active
	// maintenance window, a GO sign-off for this version, and a valid change-
	// request code. Evaluated on the build being promoted (the source's current
	// version), before any deploy, so a closed gate aborts cleanly — including
	// an auto-promote hop, which carries no change-request code and so fails
	// closed at a change-request-gated ring.
	if err := p.evaluateGates(ctx, app, nextRing.Name, version, gateInputsFrom(ctx)); err != nil {
		return Result{}, err
	}
	ctx = p.withPendingRollout(ctx, app, nextRing.Name)

	// Rule: source ring must be healthy before promoting (live check). When the
	// source ring configures a version source, this also verifies it actually
	// RUNS the version about to be promoted, not just that something answers.
	// A source ring without a health URL has nothing to probe — its recorded
	// deploy outcome already gates it, so the check is skipped.
	rep.StartStep("source-health", fmt.Sprintf("Verify %s (%s) is healthy", fromRing, version))
	if srcRC.HealthURL == "" {
		rep.FinishStep(StepSkipped, "no health url configured for "+fromRing)
	} else {
		if err := p.checker.Check(ctx, probe(srcRC, version)); err != nil {
			rep.FinishStep(StepFailed, err.Error())
			srcState.Healthy = false
			_ = p.store.UpsertRingState(ctx, srcState)
			res.Message = fmt.Sprintf("source ring %s is unhealthy, promotion aborted: %s", fromRing, err.Error())
			p.record(ctx, app, nextRing.Name, store.ActionPromote, "", version, store.ResultFailure, res.Message)
			return res, nil
		}
		rep.FinishStep(StepSuccess, "source healthy")
	}

	// The target ring may pin a deploy ref (e.g. acc -> release): it ships that
	// ref instead of the promoted version, letting "promote to acc" deploy
	// release while int/test carry main (the source-health check above still
	// used the source's real version). After a healthy deploy the recorded
	// version is upgraded to what the endpoint reports it is running.
	version = deployVersion(dstRC, version)
	res.Version = version

	dstTgt := p.target(app, nextRing.Name, dstRC)
	dstPrev := p.currentVersion(ctx, app, nextRing.Name)

	// Write-ahead journal (see Seed): lets a restart mid-promotion be recovered
	// instead of silently losing the hop's outcome.
	opID := p.journalStart(ctx, store.PendingOp{
		App: app, Ring: nextRing.Name, Action: store.ActionPromote,
		FromRing: fromRing, Version: version, PrevVersion: dstPrev,
	})
	defer p.journalEnd(opID)

	// Deploy to the target ring.
	rep.StartStep("deploy", fmt.Sprintf("Deploy %s to %s", version, nextRing.Name))
	kit, err := p.deployCollecting(ctx, func(ctx context.Context) error {
		return p.deployerFor(app).Deploy(ctx, dstTgt, version)
	})
	if err != nil {
		res.Message = "deploy to target failed: " + err.Error()
		rep.FinishStep(StepFailed, res.Message)
		p.record(ctx, app, nextRing.Name, store.ActionPromote, dstPrev, version, store.ResultFailure, res.Message)
		res.State, _ = p.store.GetRingState(ctx, app, nextRing.Name)
		return res, nil
	}
	rep.FinishStep(StepSuccess, "image set to "+version)

	// The deploy succeeded, so the cluster now runs `version`. Persist that
	// immediately (health not yet confirmed) so the stored state never lags the
	// cluster — even if the health check AND the auto-rollback below both fail.
	p.saveState(ctx, app, nextRing.Name, dstPrev, version, false)

	// Health-check the target with retries. Pinned rings check status only
	// (want=""): their concrete version is decided by the pipeline and is read
	// back from the endpoint after the check passes.
	want := version
	if dstRC.Ref != "" {
		want = ""
	}
	rep.StartStep("health", healthStepTitle(nextRing.Name, dstRC, want))
	if healthErr := p.checkWithRetries(ctx, probe(dstRC, want)); healthErr == nil {
		rep.FinishStep(StepSuccess, healthOKMsg(dstRC, want))
		if dstRC.Ref != "" {
			version = p.runningVersion(ctx, dstRC, version)
			res.Version = version
		}
		res.State = p.saveState(ctx, app, nextRing.Name, dstPrev, version, true)
		res.Success = true
		res.Message = fmt.Sprintf("promoted %s from %s to %s and healthy", version, fromRing, nextRing.Name)
		p.record(ctx, app, nextRing.Name, store.ActionPromote, dstPrev, version, store.ResultSuccess, res.Message)
		p.saveTestKit(ctx, app, nextRing.Name, version, kit)
		return res, nil
	} else {
		rep.FinishStep(StepFailed, "health check failed after retries: "+healthErr.Error())
		p.record(ctx, app, nextRing.Name, store.ActionPromote, dstPrev, version, store.ResultFailure,
			"health check failed after retries: "+healthErr.Error())
		p.log.Warn("promote health check failed, rolling back",
			"app", app, "ring", nextRing.Name, "version", version, "previous", dstPrev, "err", healthErr)
	}

	// Auto-rollback if there is a previous version. The promotion has failed
	// regardless of whether the rollback succeeds.
	if dstPrev == "" {
		rep.StartStep("rollback", "Auto-rollback")
		rep.FinishStep(StepSkipped, "no previous version to roll back to")
		res.State = p.saveState(ctx, app, nextRing.Name, dstPrev, version, false)
		res.Message = "promote failed health check and there is no previous version to roll back to"
		return res, nil
	}
	rep.StartStep("rollback", fmt.Sprintf("Auto-rollback %s to %s", nextRing.Name, dstPrev))
	st, healthy, derr := p.rollbackTo(ctx, app, nextRing.Name, dstTgt, dstRC, version, dstPrev)
	res.State = st
	res.RolledBack = derr == nil
	switch {
	case derr != nil:
		rep.FinishStep(StepFailed, derr.Error())
		res.Message = fmt.Sprintf("promote of %s failed health check and %s", version, derr.Error())
	case healthy:
		rep.FinishStep(StepSuccess, "rolled back to "+dstPrev)
		res.Message = fmt.Sprintf("promote of %s failed health check; rolled back to %s", version, dstPrev)
	default:
		rep.FinishStep(StepFailed, "rolled back to "+dstPrev+" but it is unhealthy")
		res.Message = fmt.Sprintf("promote of %s failed health check; rolled back to %s but it is unhealthy", version, dstPrev)
	}
	return res, nil
}

// Rollback returns a ring to its previous version.
func (p *Promoter) Rollback(ctx context.Context, app, ringName string) (outcome Result, outErr error) {
	start := time.Now()
	defer func() {
		metrics.ObservePromotion(app, ringName, metrics.ActionRollback, outcome.Success, time.Since(start).Seconds())
	}()
	rc, err := p.ringConfig(app, ringName)
	if err != nil {
		return Result{}, err
	}
	unlock, err := p.store.Lock(ctx, "app:"+app)
	if err != nil {
		return Result{}, fmt.Errorf("lock application: %w", err)
	}
	defer unlock()

	st, err := p.store.GetRingState(ctx, app, ringName)
	if err != nil || st.PreviousVersion == "" {
		return Result{}, ErrNothingToRollback
	}
	from, to := st.CurrentVersion, st.PreviousVersion
	tgt := p.target(app, ringName, rc)

	// Write-ahead journal (see Seed): lets a restart mid-rollback be recovered
	// instead of silently losing the outcome.
	opID := p.journalStart(ctx, store.PendingOp{
		App: app, Ring: ringName, Action: store.ActionRollback, Version: to, PrevVersion: from,
	})
	defer p.journalEnd(opID)

	rep := reporterFrom(ctx)
	res := Result{App: app, Action: store.ActionRollback, Ring: ringName, Version: to}
	rep.StartStep("rollback", fmt.Sprintf("Roll back %s from %s to %s", ringName, from, to))
	newState, healthy, derr := p.rollbackTo(ctx, app, ringName, tgt, rc, from, to)
	res.State = newState
	switch {
	case derr != nil:
		rep.FinishStep(StepFailed, derr.Error())
		res.Message = derr.Error()
	case healthy:
		rep.FinishStep(StepSuccess, "rolled back to "+to)
		res.RolledBack = true
		res.Success = true
		res.Message = fmt.Sprintf("rolled back %s from %s to %s", ringName, from, to)
	default:
		rep.FinishStep(StepFailed, "rolled back to "+to+" but it is unhealthy")
		res.RolledBack = true
		res.Message = fmt.Sprintf("rolled back to %s but it is unhealthy", to)
	}
	return res, nil
}

// RestartOptions are the caller's inputs to a restart.
type RestartOptions struct {
	// Reason is free text recorded in the history entry (e.g. "rotated DB
	// password").
	Reason string
	// Deployments optionally narrows the restart to these Deployment names;
	// empty = every target of the ring. Validated by the app's deployer.
	Deployments []string
}

// ValidateRestart checks a restart's preconditions without performing it: the
// ring must be configured and have a current version, and the app's deployer
// must be able to restart it with the requested Deployments. The API layer
// calls it before accepting an async restart so a bad request is rejected with
// a 4xx instead of spawning a doomed job.
func (p *Promoter) ValidateRestart(ctx context.Context, app, ringName string, deployments []string) error {
	_, _, err := p.restartPreconditions(ctx, app, ringName, deployments)
	return err
}

// restartPreconditions resolves the ring's config and stored state, failing
// when the ring is unknown, has nothing running, or the deployer refuses the
// request (restart unsupported / invalid Deployment names).
func (p *Promoter) restartPreconditions(ctx context.Context, app, ringName string, deployments []string) (config.RingConfig, store.RingState, error) {
	rc, err := p.ringConfig(app, ringName)
	if err != nil {
		return config.RingConfig{}, store.RingState{}, err
	}
	st, err := p.store.GetRingState(ctx, app, ringName)
	if err != nil || st.CurrentVersion == "" {
		return config.RingConfig{}, store.RingState{}, ErrNothingToRestart
	}
	// Name shape (DNS-1123, at most 20) is checked for every deployer; the
	// deployer then decides whether it can act on those names.
	if err := deployer.ValidateDeploymentNames(deployments); err != nil {
		return config.RingConfig{}, store.RingState{}, err
	}
	req := deployer.RestartRequest{Version: st.CurrentVersion, Deployments: deployments}
	if err := p.deployerFor(app).ValidateRestart(p.target(app, ringName, rc), req); err != nil {
		return config.RingConfig{}, store.RingState{}, err
	}
	return rc, st, nil
}

// Restart restarts a ring's running instances on the version they already run
// (e.g. so pods re-read a rotated Secret), health-checks the ring, and records
// a "restart" history entry. Re-seeding the same version cannot do this: the
// deploy would set an unchanged image tag, which is a no-op.
//
// A restart is NOT a promotion: no new version enters the ring, so the
// promotion-policy gates (maintenance window, QA sign-off, change request,
// Grafana) — which guard version changes — deliberately do not apply. The
// production password still does; the API layer enforces it.
//
// current_version / previous_version are never changed; only the ring's
// health flag is refreshed from the post-restart check. There is no
// auto-rollback (nothing to roll back to — the version is unchanged) and no
// write-ahead journal entry: an interrupted restart leaves no state transition
// to recover, since the ring still runs the version it ran before.
func (p *Promoter) Restart(ctx context.Context, app, ringName string, opts RestartOptions) (outcome Result, outErr error) {
	start := time.Now()
	defer func() {
		metrics.ObservePromotion(app, ringName, metrics.ActionRestart, outcome.Success, time.Since(start).Seconds())
	}()
	if _, _, err := p.restartPreconditions(ctx, app, ringName, opts.Deployments); err != nil {
		return Result{}, err
	}

	// Same lock as seed/promote/rollback, so a restart can never race a deploy
	// of the same application.
	unlock, err := p.store.Lock(ctx, "app:"+app)
	if err != nil {
		return Result{}, fmt.Errorf("lock application: %w", err)
	}
	defer unlock()

	// Re-read under the lock: a deploy that finished while we waited may have
	// moved the ring to a new version, and that is the one to restart.
	rc, st, err := p.restartPreconditions(ctx, app, ringName, opts.Deployments)
	if err != nil {
		return Result{}, err
	}
	// History records the running version as to_version with an empty
	// from_version: no version transition happened, and the UI renders an entry
	// without a "from" as just the version.
	version := st.CurrentVersion
	suffix := restartSuffix(opts)

	rep := reporterFrom(ctx)
	tgt := p.target(app, ringName, rc)
	req := deployer.RestartRequest{Version: version, Deployments: opts.Deployments}
	res := Result{App: app, Action: store.ActionRestart, Ring: ringName, Version: version}

	rep.StartStep("restart", fmt.Sprintf("Restart %s on %s", ringName, version))
	if len(opts.Deployments) > 0 {
		rep.Log("deployments: " + strings.Join(opts.Deployments, " "))
	}
	if err := p.deployerFor(app).Restart(ctx, tgt, req); err != nil {
		// The restart never happened (or did not complete), so leave the stored
		// state untouched.
		res.Message = "restart failed: " + err.Error() + suffix
		rep.FinishStep(StepFailed, res.Message)
		res.State = st
		p.record(ctx, app, ringName, store.ActionRestart, "", version, store.ResultFailure, res.Message)
		return res, nil
	}
	rep.FinishStep(StepSuccess, "restarted on "+version)

	// The same post-deploy health check a seed runs. Pinned rings check status
	// only (want=""), like every other path.
	want := version
	if rc.Ref != "" {
		want = ""
	}
	rep.StartStep("health", healthStepTitle(ringName, rc, want))
	healthErr := p.checkWithRetries(ctx, probe(rc, want))
	healthy := healthErr == nil
	res.State = p.saveState(ctx, app, ringName, st.PreviousVersion, version, healthy)
	res.Success = healthy
	if healthy {
		rep.FinishStep(StepSuccess, healthOKMsg(rc, want))
		res.Message = fmt.Sprintf("restarted %s on %s and healthy%s", ringName, version, suffix)
		p.record(ctx, app, ringName, store.ActionRestart, "", version, store.ResultSuccess, res.Message)
		return res, nil
	}
	rep.FinishStep(StepFailed, healthErr.Error())
	res.Message = "restarted but health check failed: " + healthErr.Error() + suffix
	p.record(ctx, app, ringName, store.ActionRestart, "", version, store.ResultFailure, res.Message)
	return res, nil
}

// restartSuffix renders a restart's Deployment list and reason for its history
// message, e.g. " [deployments: jobshout-api jobshout-web] (reason: rotated)".
func restartSuffix(opts RestartOptions) string {
	var b strings.Builder
	if len(opts.Deployments) > 0 {
		b.WriteString(" [deployments: " + strings.Join(opts.Deployments, " ") + "]")
	}
	if opts.Reason != "" {
		b.WriteString(" (reason: " + opts.Reason + ")")
	}
	return b.String()
}

// rollbackTo deploys `to` on the target, health-checks it, persists the state
// (current=to, previous=from) and records a rollback history entry. It returns
// the resulting state, whether the rolled-back version is healthy, and a
// non-nil error only if the rollback deploy itself failed.
func (p *Promoter) rollbackTo(ctx context.Context, app, ringName string, tgt deployer.Target, rc config.RingConfig, from, to string) (store.RingState, bool, error) {
	reporterFrom(ctx).Log("deploying previous version " + to)
	if err := p.deployerFor(app).Deploy(ctx, tgt, to); err != nil {
		msg := fmt.Sprintf("rollback deploy to %s failed: %s", to, err.Error())
		p.record(ctx, app, ringName, store.ActionRollback, from, to, store.ResultFailure, msg)
		st, _ := p.store.GetRingState(ctx, app, ringName)
		return st, false, errors.New(msg)
	}
	// A pinned ring's health check cannot demand a version — the pipeline
	// decides what the pin ships, and a rollback to old state may redeploy the
	// pin itself (e.g. "release"). Check status only, like the forward paths,
	// and read the running version back for the record.
	want := to
	if rc.Ref != "" {
		want = ""
	}
	healthy := p.checkWithRetries(ctx, probe(rc, want)) == nil
	if healthy && rc.Ref != "" {
		if vr, ok := p.checker.(health.VersionReporter); ok && verifiesVersion(rc) {
			if v, err := vr.ReportedVersion(ctx, probe(rc, "")); err == nil && v != "" {
				reporterFrom(ctx).Log("endpoint reports " + v)
				to = v
			}
		}
	}
	st := p.saveState(ctx, app, ringName, from, to, healthy)
	if healthy {
		p.record(ctx, app, ringName, store.ActionRollback, from, to, store.ResultSuccess,
			fmt.Sprintf("rolled back to %s", to))
	} else {
		p.record(ctx, app, ringName, store.ActionRollback, from, to, store.ResultFailure,
			fmt.Sprintf("rolled back to %s but it is unhealthy", to))
	}
	return st, healthy, nil
}

// checkWithRetries runs the health check up to retry.Count+1 times, waiting
// retry.Delay between attempts.
func (p *Promoter) checkWithRetries(ctx context.Context, pr health.Probe) error {
	rep := reporterFrom(ctx)
	// A ring without a health URL has nothing to probe (e.g. a TestFlight
	// release): the deploy outcome — for github apps, the workflow's own
	// success — is the health signal.
	if pr.URL == "" {
		rep.Log("no health_url configured for this ring — the deploy outcome is the health signal")
		return nil
	}
	attempts := p.retryCount + 1
	if attempts < 1 {
		attempts = 1
	}
	// A go-around with the "patient" remedy multiplies the attempts.
	attempts *= healthPatience(ctx)
	var err error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			rep.Log(fmt.Sprintf("waiting %s before retry", p.retryDelay))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(p.retryDelay):
			}
		}
		if err = p.checker.Check(ctx, pr); err == nil {
			rep.Log(fmt.Sprintf("attempt %d/%d: healthy", i+1, attempts))
			return nil
		}
		rep.Log(fmt.Sprintf("attempt %d/%d failed: %s", i+1, attempts, err))
		p.log.Warn("health check attempt failed", "url", pr.URL, "attempt", i+1, "attempts", attempts, "err", err)
	}
	return err
}

// probe builds the health probe for one ring. wantVersion, when non-empty and
// the ring configures a version source, additionally requires the endpoint to
// report exactly that version; rings without a version source keep the plain
// status check.
func probe(rc config.RingConfig, wantVersion string) health.Probe {
	return health.Probe{
		URL:           rc.HealthURL,
		ExpectStatus:  rc.HealthExpectStatus,
		WantVersion:   wantVersion,
		VersionField:  rc.HealthVersionField,
		VersionHeader: rc.HealthVersionHeader,
	}
}

// verifiesVersion reports whether health checks for this ring compare the
// endpoint's reported version against the deployed one.
func verifiesVersion(rc config.RingConfig) bool {
	return rc.HealthVersionField != "" || rc.HealthVersionHeader != ""
}

// healthStepTitle describes the post-deploy health step, making it visible in
// the step log when the running version is verified rather than assumed. want
// is empty when no version is enforced (e.g. ref-pinned rings).
func healthStepTitle(ringName string, rc config.RingConfig, want string) string {
	if want != "" && verifiesVersion(rc) {
		return fmt.Sprintf("Health check %s (must report version %s)", ringName, want)
	}
	return fmt.Sprintf("Health check %s", ringName)
}

// healthOKMsg describes a passed post-deploy health check.
func healthOKMsg(rc config.RingConfig, want string) string {
	if rc.HealthURL == "" {
		return "no health url configured — deploy succeeded, which is the signal"
	}
	if want != "" && verifiesVersion(rc) {
		return fmt.Sprintf("healthy and confirmed running %s", want)
	}
	return "healthy"
}

// saveState persists current=cur, previous=prev, healthy and returns the state.
func (p *Promoter) saveState(ctx context.Context, app, ringName, prev, cur string, healthy bool) store.RingState {
	st := store.RingState{
		App:             app,
		Ring:            ringName,
		CurrentVersion:  cur,
		PreviousVersion: prev,
		Healthy:         healthy,
	}
	if err := p.store.UpsertRingState(ctx, st); err != nil {
		p.log.Error("save ring state failed", "err", err, "app", app, "ring", ringName)
	}
	// Reflect the stored timestamp in the returned value.
	if saved, err := p.store.GetRingState(ctx, app, ringName); err == nil {
		return saved
	}
	return st
}

func (p *Promoter) record(ctx context.Context, app, ringName, action, from, to, result, msg string) {
	entry := store.HistoryEntry{
		App: app, Ring: ringName, Action: action,
		FromVersion: from, ToVersion: to, Result: result, Message: msg,
		CorrelationID: correlationFrom(ctx),
	}
	// Failures keep the step logs collected so far (when the reporter can
	// provide them) so they can be diagnosed properly later, after the
	// in-memory job is gone. The store retains them for the newest
	// KeepFailureLogs failures per app.
	if result == store.ResultFailure {
		if lp, ok := reporterFrom(ctx).(StepLogsProvider); ok {
			entry.Logs = lp.StepLogs()
		}
	}
	if err := p.store.AddHistory(ctx, entry); err != nil {
		p.log.Error("record history failed", "err", err, "app", app, "ring", ringName, "action", action)
	}
	p.audit(ctx, store.AuditEvent{
		App: app, Ring: ringName, Category: store.AuditOperation, Action: action,
		Version: to,
		Detail:  auditDetail(map[string]string{"from_version": from, "result": result, "message": msg}),
	})
}

func (p *Promoter) currentVersion(ctx context.Context, app, ringName string) string {
	if st, err := p.store.GetRingState(ctx, app, ringName); err == nil {
		return st.CurrentVersion
	}
	return ""
}

func (p *Promoter) ringConfig(app, ringName string) (config.RingConfig, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return config.RingConfig{}, ErrAppNotFound
	}
	if !ring.IsValid(ringName) {
		return config.RingConfig{}, ErrRingNotConfigured
	}
	rc, ok := ac.Rings[ringName]
	if !ok {
		return config.RingConfig{}, ErrRingNotConfigured
	}
	return rc, nil
}

func (p *Promoter) target(app, ringName string, rc config.RingConfig) deployer.Target {
	return deployer.Target{
		App:        app,
		Ring:       ringName,
		Namespace:  rc.Namespace,
		Deployment: rc.Deployment,
		Container:  rc.Container,
		Image:      rc.Image,
		TargetEnv:  rc.TargetEnv,
		// An app's rollout_timeout (kubectl rollout status); 0 = the default.
		RolloutTimeout: p.rolloutTimeout(app),
	}
}

func (p *Promoter) rolloutTimeout(app string) time.Duration {
	if ac, ok := p.cfg.App(app); ok {
		return ac.RolloutTimeout.Std()
	}
	return 0
}

// deployVersion returns the version to actually deploy to a ring. When a ring
// pins a `ref` (e.g. acc -> release), that ref overrides the seeded/promoted
// version — the pipeline behind such a ring often requires the literal ref
// (diytaxreturn's guard job refuses acc deploys unless DEPLOY_BRANCH=release).
// Rings without a ref use the given version unchanged.
func deployVersion(rc config.RingConfig, version string) string {
	if rc.Ref != "" {
		return rc.Ref
	}
	return version
}

// runningVersion asks a ring's health endpoint which version it is actually
// running (per health_version_field / _header) and returns it, falling back to
// `pin` when the endpoint cannot say. Used after deploying a ref-pinned ring:
// the pipeline decides what the ref ships (it may even merge the ref forward
// first), so the concrete version is only knowable afterwards — and recording
// it means the UI shows "v1.0.36" instead of the word "release".
func (p *Promoter) runningVersion(ctx context.Context, rc config.RingConfig, pin string) string {
	vr, ok := p.checker.(health.VersionReporter)
	if !ok || !verifiesVersion(rc) {
		return pin
	}
	rep := reporterFrom(ctx)
	rep.StartStep("record-version", fmt.Sprintf("Identify the build %s shipped", pin))
	v, err := vr.ReportedVersion(ctx, probe(rc, ""))
	if err != nil || v == "" {
		rep.FinishStep(StepSkipped, fmt.Sprintf("endpoint did not report a version (%v); recording %q", err, pin))
		return pin
	}
	rep.FinishStep(StepSuccess, fmt.Sprintf("%s is running %s", pin, v))
	return v
}
