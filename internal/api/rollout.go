package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/example/ring-promoter/internal/promoter"
)

// An ordered group promotion ("rollout") runs its steps one after another:
// every app in a step promotes in parallel, and the next step starts only
// once all of them deployed healthily. Any failure — a failed deploy (which
// the promoter has already rolled back) or a gate that closed in the
// meantime — stops the rollout, and every later app is marked skipped.
//
// The production password is checked once, when the rollout is requested;
// later steps run server-side and never ask again.

const (
	rolloutRunning = "running"
	rolloutSuccess = "success"
	rolloutFailed  = "failed"

	stepWaiting = "waiting"
	stepRunning = "running"
	stepSuccess = "success"
	stepFailed  = "failed"
	stepSkipped = "skipped"

	maxRollouts = 50
)

type rolloutApp struct {
	App    string `json:"app"`
	Status string `json:"status"`
	JobID  string `json:"job_id,omitempty"`
	Error  string `json:"error,omitempty"`
}

type rolloutStage struct {
	Status string       `json:"status"`
	Apps   []rolloutApp `json:"apps"`
}

type rolloutView struct {
	ID         string         `json:"id"`
	FromRing   string         `json:"from_ring"`
	ToRing     string         `json:"to_ring"`
	Status     string         `json:"status"`
	Stages     []rolloutStage `json:"stages"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
}

type rollout struct {
	mu sync.Mutex
	v  rolloutView
}

func (r *rollout) snapshot() rolloutView {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.v
	out.Stages = make([]rolloutStage, len(r.v.Stages))
	for i, st := range r.v.Stages {
		out.Stages[i] = rolloutStage{Status: st.Status, Apps: append([]rolloutApp(nil), st.Apps...)}
	}
	return out
}

func (r *rollout) update(fn func(v *rolloutView)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.v)
}

// rollouts keeps the most recent rollouts in memory (like jobs: progress is
// for watching, the audit ledger and job history are the durable record).
type rollouts struct {
	mu    sync.Mutex
	byID  map[string]*rollout
	order []string
}

func (rs *rollouts) add(r *rollout) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.byID == nil {
		rs.byID = map[string]*rollout{}
	}
	rs.byID[r.v.ID] = r
	rs.order = append(rs.order, r.v.ID)
	for len(rs.order) > maxRollouts {
		delete(rs.byID, rs.order[0])
		rs.order = rs.order[1:]
	}
}

func (rs *rollouts) get(id string) (*rollout, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	r, ok := rs.byID[id]
	return r, ok
}

func newRolloutID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "ro_" + hex.EncodeToString(b)
}

// startRollout runs stages in order in the background. The caller has
// already checked the password and validated every app's first hop.
func (s *Server) startRollout(base context.Context, fromRing, toRing string, stages [][]string) *rollout {
	r := &rollout{v: rolloutView{
		ID: newRolloutID(), FromRing: fromRing, ToRing: toRing,
		Status: rolloutRunning, StartedAt: time.Now().UTC(),
	}}
	for _, st := range stages {
		apps := make([]rolloutApp, len(st))
		for i, a := range st {
			apps[i] = rolloutApp{App: a, Status: stepWaiting}
		}
		r.v.Stages = append(r.v.Stages, rolloutStage{Status: stepWaiting, Apps: apps})
	}
	s.rollouts.add(r)
	ctx := context.WithoutCancel(base)
	go s.runRollout(ctx, r, fromRing, toRing, stages)
	return r
}

func (s *Server) runRollout(ctx context.Context, r *rollout, fromRing, toRing string, stages [][]string) {
	finish := func(status string) {
		r.update(func(v *rolloutView) {
			t := time.Now().UTC()
			v.Status, v.FinishedAt = status, &t
		})
	}
	skipFrom := func(stage int) {
		r.update(func(v *rolloutView) {
			for i := stage; i < len(v.Stages); i++ {
				if v.Stages[i].Status == stepWaiting {
					v.Stages[i].Status = stepSkipped
				}
				for j := range v.Stages[i].Apps {
					if v.Stages[i].Apps[j].Status == stepWaiting {
						v.Stages[i].Apps[j].Status = stepSkipped
						v.Stages[i].Apps[j].Error = "an earlier step did not succeed"
					}
				}
			}
		})
	}
	for si, st := range stages {
		// Gates are re-checked at the moment each step starts: a window may
		// have closed while the step before it was deploying.
		if si > 0 {
			var blocked bool
			for ai, app := range st {
				if err := s.prom.ValidatePromote(ctx, app, fromRing); err != nil {
					blocked = true
					r.update(func(v *rolloutView) {
						v.Stages[si].Apps[ai].Status = stepFailed
						v.Stages[si].Apps[ai].Error = err.Error()
					})
				}
			}
			if blocked {
				r.update(func(v *rolloutView) { v.Stages[si].Status = stepFailed })
				skipFrom(si)
				finish(rolloutFailed)
				return
			}
		}
		r.update(func(v *rolloutView) { v.Stages[si].Status = stepRunning })
		jobs := make([]*Job, len(st))
		for ai, app := range st {
			jobs[ai] = s.jobs.runOn(ctx, s.goAroundTimeout(app), app, "promote", toRing, func(ctx context.Context) (promoter.Result, error) {
				return s.prom.Promote(ctx, app, fromRing)
			})
			id := jobs[ai].id()
			r.update(func(v *rolloutView) {
				v.Stages[si].Apps[ai].Status = stepRunning
				v.Stages[si].Apps[ai].JobID = id
			})
		}
		ok := true
		for ai, j := range jobs {
			final := j.wait()
			status, msg := stepSuccess, ""
			if final.Status != jobSuccess {
				ok = false
				status, msg = stepFailed, final.Error
				if msg == "" && final.Result != nil {
					msg = final.Result.Message
				}
				if msg == "" {
					msg = "promotion failed"
				}
			}
			r.update(func(v *rolloutView) {
				v.Stages[si].Apps[ai].Status = status
				v.Stages[si].Apps[ai].Error = msg
			})
		}
		if !ok {
			r.update(func(v *rolloutView) { v.Stages[si].Status = stepFailed })
			skipFrom(si + 1)
			finish(rolloutFailed)
			return
		}
		r.update(func(v *rolloutView) { v.Stages[si].Status = stepSuccess })
	}
	finish(rolloutSuccess)
}

func (s *Server) handleGetRollout(w http.ResponseWriter, r *http.Request) {
	ro, ok := s.rollouts.get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("rollout not found"))
		return
	}
	writeJSON(w, http.StatusOK, ro.snapshot())
}
