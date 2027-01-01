package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/example/ring-promoter/internal/promoter"
	"github.com/example/ring-promoter/internal/ring"
)

// maxBatchApps bounds one batch promotion. A fleet is a few dozen apps; the
// limit only stops a runaway request from spawning thousands of jobs.
const maxBatchApps = 200

// batchPromoteResult is one app's outcome in a batch promotion: either the
// job that is now running, or why this app was not started.
type batchPromoteResult struct {
	App    string `json:"app"`
	JobID  string `json:"job_id,omitempty"`
	Error  string `json:"error,omitempty"`
	Status int    `json:"status,omitempty"`
}

// handleBatchPromote promotes several applications from the same ring in one
// request — typically every app in a group. The production password, when
// the target is production, is checked ONCE for the whole batch, so an
// operator types it once instead of once per app.
//
// Nothing else is relaxed: every app is validated against its own gates
// (maintenance windows, sign-offs, change requests, Grafana, AI crew,
// security) exactly as a single promotion is, and gets its own job with its
// own health checks and automatic rollback. Overrides are deliberately not
// accepted here — overruling a no-go is a per-app judgement, made in that
// app's own promote dialog.
//
//	POST /api/promote/batch
//	{"apps":["a","b"],"from_ring":"acc","password":"…","cr_code":"…"}
//	{"stages":[["db-migrate"],["api"],["web","worker"]],"from_ring":"acc",…}
//
// With apps, everything starts at once. The response is 200 with one result
// per app (in request order) whenever the request itself was valid, even if
// some apps could not start.
//
// With stages, the promotion is ORDERED (see rollout.go): step 1 starts now,
// and each later step only after the one before it fully succeeded. The order
// must respect the dependency map. Every app's gates are checked up front and
// if any app is blocked nothing starts (409, with per-app results) — an
// ordered rollout that can't finish shouldn't begin. The response carries a
// rollout_id to follow at GET /api/promote/rollouts/{id}.
//
// Either way: 403 when the production password is missing or wrong, and then
// nothing starts.
func (s *Server) handleBatchPromote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apps     []string   `json:"apps"`
		Stages   [][]string `json:"stages,omitempty"`
		FromRing string     `json:"from_ring"`
		Password string     `json:"password,omitempty"`
		CRCode   string     `json:"cr_code,omitempty"`
		SRCode   string     `json:"sr_code,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	ordered := len(body.Stages) > 0
	if ordered && len(body.Apps) > 0 {
		writeError(w, http.StatusBadRequest, errors.New("send apps or stages, not both"))
		return
	}
	var apps []string
	if ordered {
		for _, st := range body.Stages {
			apps = append(apps, st...)
		}
	} else {
		apps = dedupe(body.Apps)
	}
	if len(apps) == 0 {
		writeError(w, http.StatusBadRequest, errors.New("apps must list at least one application"))
		return
	}
	if len(apps) > maxBatchApps {
		writeError(w, http.StatusBadRequest, errors.New("too many applications in one batch"))
		return
	}
	target, ok := ring.Next(body.FromRing)
	if !ok {
		writeError(w, statusForErr(promoter.ErrNoNextRing), promoter.ErrNoNextRing)
		return
	}
	// One password check covers the whole batch.
	if target.Name == prodRing() && !s.checkProdPassword(w, body.Password) {
		return
	}
	gates := promoter.GateInputs{
		ChangeRequestCode:  body.CRCode,
		ServiceRequestCode: body.SRCode,
	}
	gateCtx := promoter.WithGateInputs(r.Context(), gates)
	if ordered {
		s.startOrdered(w, gateCtx, body.FromRing, target.Name, apps, body.Stages)
		return
	}
	results := make([]batchPromoteResult, 0, len(apps))
	started := 0
	for _, app := range apps {
		if err := s.prom.ValidatePromote(gateCtx, app, body.FromRing); err != nil {
			results = append(results, batchPromoteResult{App: app, Error: err.Error(), Status: statusForErr(err)})
			continue
		}
		job := s.jobs.runOn(gateCtx, s.goAroundTimeout(app), app, "promote", target.Name, func(ctx context.Context) (promoter.Result, error) {
			return s.prom.Promote(ctx, app, body.FromRing)
		})
		results = append(results, batchPromoteResult{App: app, JobID: job.id()})
		started++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from_ring": body.FromRing,
		"to_ring":   target.Name,
		"started":   started,
		"results":   results,
	})
}

// dedupe drops empty names and repeats, keeping first-seen order.
func dedupe(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// startOrdered validates an ordered batch in full and, only if every app can
// go, starts the rollout.
func (s *Server) startOrdered(w http.ResponseWriter, ctx context.Context, fromRing, toRing string, apps []string, stages [][]string) {
	if err := s.prom.CheckOrder(ctx, apps, stages); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	results := make([]batchPromoteResult, 0, len(apps))
	blocked := false
	for _, app := range apps {
		res := batchPromoteResult{App: app}
		if err := s.prom.ValidatePromote(ctx, app, fromRing); err != nil {
			res.Error, res.Status, blocked = err.Error(), statusForErr(err), true
		}
		results = append(results, res)
	}
	if blocked {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":     "some apps can't be promoted, so the ordered rollout did not start",
			"from_ring": fromRing,
			"to_ring":   toRing,
			"started":   0,
			"results":   results,
		})
		return
	}
	ro := s.startRollout(ctx, fromRing, toRing, stages)
	writeJSON(w, http.StatusOK, map[string]any{
		"from_ring":  fromRing,
		"to_ring":    toRing,
		"started":    len(stages[0]),
		"results":    results,
		"rollout_id": ro.v.ID,
		"rollout":    ro.snapshot(),
	})
}

// OrderPlanner asks the model to order a group promotion. The diagnose
// client implements it; any other Diagnoser simply has no AI ordering.
type OrderPlanner interface {
	PromotionOrder(ctx context.Context, report string) (string, error)
}

// handlePromotionPlan suggests the order for promoting apps from a ring: the
// dependency map's order always, and — with {"ai":true} on a server with AI
// — the model's refinement (e.g. migrations and databases first), accepted
// only if it keeps every dependency edge. If the model's answer is unusable
// the dependency order comes back with a note, never an error.
//
//	POST /api/promote/plan {"apps":[…],"from_ring":"acc","ai":true}
func (s *Server) handlePromotionPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apps     []string `json:"apps"`
		FromRing string   `json:"from_ring"`
		AI       bool     `json:"ai,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	apps := dedupe(body.Apps)
	if len(apps) == 0 || len(apps) > maxBatchApps {
		writeError(w, http.StatusBadRequest, errors.New("apps must list between 1 and 200 applications"))
		return
	}
	target, ok := ring.Next(body.FromRing)
	if !ok {
		writeError(w, statusForErr(promoter.ErrNoNextRing), promoter.ErrNoNextRing)
		return
	}
	base, err := s.prom.TopologyOrder(r.Context(), apps)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	out := map[string]any{"order": base, "ai_available": false}
	op, _ := s.diag.(OrderPlanner)
	if op != nil {
		out["ai_available"] = true
	}
	if !body.AI || op == nil || len(apps) < 2 {
		writeJSON(w, http.StatusOK, out)
		return
	}
	report, err := s.prom.OrderReport(r.Context(), apps, target.Name, base)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), diagnoseTimeout)
	defer cancel()
	// Models occasionally drop an app or break an edge; one retry usually
	// fixes it. Whatever comes back is checked, never trusted.
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		raw, err := op.PromotionOrder(ctx, report)
		if err != nil {
			out["ai_error"] = "The AI could not suggest an order: " + err.Error()
			writeJSON(w, http.StatusOK, out)
			return
		}
		ai, err := promoter.ParseOrder(raw)
		if err == nil {
			ai = promoter.RepairOrder(ai, apps)
			err = s.prom.CheckOrder(r.Context(), apps, ai.Stages)
		}
		if err == nil {
			out["order"] = ai
			writeJSON(w, http.StatusOK, out)
			return
		}
		lastErr = err
	}
	out["ai_error"] = "The AI's order was not used: " + lastErr.Error()
	writeJSON(w, http.StatusOK, out)
}
