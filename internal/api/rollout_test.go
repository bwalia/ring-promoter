package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/deployer"
	"github.com/example/ring-promoter/internal/health"
	"github.com/example/ring-promoter/internal/promoter"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
)

// failOn fails the health check of exactly one URL.
type failOn string

func (f failOn) Check(_ context.Context, p health.Probe) error {
	if p.URL == string(f) {
		return errors.New("unhealthy")
	}
	return nil
}

// newFleetServer: db <- api <- web (web depends on api, api on db), plus an
// independent docs app. Everything is seeded up to acc.
func newFleetServer(t *testing.T, checker health.Checker) http.Handler {
	t.Helper()
	return newFleetServerWithAI(t, checker, nil)
}

func newFleetServerWithAI(t *testing.T, checker health.Checker, diag Diagnoser) http.Handler {
	t.Helper()
	mk := func(name string, deps ...string) config.AppConfig {
		rings := map[string]config.RingConfig{}
		for _, r := range ring.Names() {
			rings[r] = config.RingConfig{
				Namespace: r, Deployment: name, Container: name,
				Image: "repo/" + name, HealthURL: "health://" + name + "/" + r,
			}
		}
		return config.AppConfig{Name: name, DependsOn: deps, Rings: rings}
	}
	zero := 0
	delay := config.Duration(time.Millisecond)
	cfg := &config.Config{
		APIToken: "tok",
		Retry:    config.RetryConfig{Count: &zero, Delay: &delay},
		Apps:     []config.AppConfig{mk("db"), mk("api", "db"), mk("web", "api"), mk("docs")},
	}
	st := store.NewMemory()
	prom := promoter.New(cfg, st, nil, deployer.NewLogDeployer(nil), checker, nil)
	h := NewServer(prom, "tok", fixturePW, http.NotFoundHandler(), time.Minute, nil, BuildInfo{}, diag).Handler()
	for _, app := range []string{"db", "api", "web", "docs"} {
		for _, step := range []struct{ path, body string }{
			{"/api/apps/" + app + "/seed", `{"ring":"int","version":"v1"}`},
			{"/api/apps/" + app + "/promote", `{"from_ring":"int"}`},
			{"/api/apps/" + app + "/promote", `{"from_ring":"test"}`},
		} {
			if rec := doJSON(t, h, "POST", step.path, step.body); rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", step.path, rec.Code, rec.Body)
			}
		}
	}
	return h
}

func waitRollout(t *testing.T, h http.Handler, id string) rolloutView {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := doJSON(t, h, "GET", "/api/promote/rollouts/"+id, "")
		var v rolloutView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("decode rollout: %v %s", err, rec.Body)
		}
		if v.Status != rolloutRunning {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("rollout did not finish")
	return rolloutView{}
}

func TestPlan_FollowsDependencies(t *testing.T) {
	h := newFleetServer(t, health.AlwaysHealthy{})
	rec := doJSON(t, h, "POST", "/api/promote/plan", `{"apps":["web","docs","api","db"],"from_ring":"acc"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Order promoter.PromotionOrder `json:"order"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(out.Order.Stages)
	if string(got) != `[["docs","db"],["api"],["web"]]` {
		t.Fatalf("stages = %s", got)
	}
}

func TestRollout_OrderedOnePassword(t *testing.T) {
	h := newFleetServer(t, health.AlwaysHealthy{})
	body := `{"stages":[["db","docs"],["api"],["web"]],"from_ring":"acc"`
	if rec := doJSON(t, h, "POST", "/api/promote/batch", body+`}`); rec.Code != http.StatusForbidden {
		t.Fatalf("no password: want 403, got %d", rec.Code)
	}
	// An order that breaks a dependency is refused.
	if rec := doJSON(t, h, "POST", "/api/promote/batch", `{"stages":[["web"],["api","db","docs"]],"from_ring":"acc",`+pwField(fixturePW)+`}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "earlier step") {
		t.Fatalf("bad order: want 400, got %d %s", rec.Code, rec.Body)
	}
	rec := doJSON(t, h, "POST", "/api/promote/batch", body+`,`+pwField(fixturePW)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ordered: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		RolloutID string `json:"rollout_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	v := waitRollout(t, h, out.RolloutID)
	if v.Status != rolloutSuccess {
		t.Fatalf("rollout: %+v", v)
	}
	for _, st := range v.Stages {
		for _, a := range st.Apps {
			if a.Status != stepSuccess || a.JobID == "" {
				t.Fatalf("app %+v", a)
			}
		}
	}
}

// A failed step stops the rollout: later apps are skipped, never deployed.
func TestRollout_StopsOnFailure(t *testing.T) {
	h := newFleetServer(t, failOn("health://api/prod"))
	rec := doJSON(t, h, "POST", "/api/promote/batch", `{"stages":[["db"],["api"],["web"]],"from_ring":"acc",`+pwField(fixturePW)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("ordered: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		RolloutID string `json:"rollout_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	v := waitRollout(t, h, out.RolloutID)
	if v.Status != rolloutFailed {
		t.Fatalf("want failed, got %+v", v)
	}
	if s := v.Stages[0].Apps[0].Status; s != stepSuccess {
		t.Fatalf("db: %s", s)
	}
	if s := v.Stages[1].Apps[0].Status; s != stepFailed {
		t.Fatalf("api: %s", s)
	}
	if a := v.Stages[2].Apps[0]; a.Status != stepSkipped || a.JobID != "" {
		t.Fatalf("web should be skipped: %+v", a)
	}
	// web's prod ring was never touched.
	rings := doJSON(t, h, "GET", "/api/apps/web/rings", "")
	if strings.Contains(rings.Body.String(), `"prod"`) {
		var rv struct {
			Rings []struct {
				Ring           struct{ Name string } `json:"ring"`
				CurrentVersion string                `json:"current_version"`
			} `json:"rings"`
		}
		_ = json.Unmarshal(rings.Body.Bytes(), &rv)
		for _, r := range rv.Rings {
			if r.Ring.Name == "prod" && r.CurrentVersion != "" {
				t.Fatalf("web prod should be empty, got %q", r.CurrentVersion)
			}
		}
	}
}

// If any app in an ordered batch is blocked up front, nothing starts.
func TestRollout_BlockedUpFrontStartsNothing(t *testing.T) {
	h := newFleetServer(t, health.AlwaysHealthy{})
	// "ghost" isn't a configured app, so its step can never run.
	rec := doJSON(t, h, "POST", "/api/promote/batch", `{"stages":[["db"],["ghost"]],"from_ring":"acc",`+pwField(fixturePW)+`}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("want 409, got %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"started":0`) {
		t.Fatalf("nothing should start: %s", rec.Body)
	}
}

// fakeOrderAI answers every ordering request with a fixed JSON reply.
type fakeOrderAI string

func (fakeOrderAI) Diagnose(context.Context, string) (string, error) { return "", nil }
func (f fakeOrderAI) PromotionOrder(context.Context, string) (string, error) {
	return string(f), nil
}

func TestPlan_AIOrderIsCheckedAgainstDependencies(t *testing.T) {
	plan := func(h http.Handler) map[string]json.RawMessage {
		rec := doJSON(t, h, "POST", "/api/promote/plan", `{"apps":["web","docs","api","db"],"from_ring":"acc","ai":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("plan: %d %s", rec.Code, rec.Body)
		}
		var out map[string]json.RawMessage
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}

	good := fakeOrderAI(`{"summary":"db first","stages":[{"apps":["db"],"reason":"migrations"},{"apps":["api","docs"]},{"apps":["web"]}]}`)
	out := plan(newFleetServerWithAI(t, health.AlwaysHealthy{}, good))
	var order promoter.PromotionOrder
	_ = json.Unmarshal(out["order"], &order)
	if order.Source != "ai" || order.Reasons["db"] != "migrations" {
		t.Fatalf("AI order should be used: %+v", order)
	}

	// web before api breaks a dependency: fall back to the dependency order.
	bad := fakeOrderAI(`{"stages":[{"apps":["web","db","docs"]},{"apps":["api"]}]}`)
	out = plan(newFleetServerWithAI(t, health.AlwaysHealthy{}, bad))
	_ = json.Unmarshal(out["order"], &order)
	if order.Source != "topology" || len(out["ai_error"]) == 0 {
		t.Fatalf("bad AI order should be rejected: %s", out["ai_error"])
	}
}
