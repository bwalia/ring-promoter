package promoter

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/deployer"
	"github.com/example/ring-promoter/internal/store"
)

// goAroundHarness is the standard harness with a go-around policy of n
// attempts and a 1ms backoff, so tests do not wait.
func goAroundHarness(t *testing.T, n int, ai bool) (*Promoter, *fakeDeployer, *scriptedChecker, store.Store) {
	t.Helper()
	dep := newFakeDeployer()
	chk := newScriptedChecker(dep)
	st := store.NewMemory()
	cfg := testConfig(0)
	b := config.Duration(time.Millisecond)
	cfg.Apps[0].GoAround = &config.GoAroundConfig{MaxAttempts: &n, Backoff: &b, MaxBackoff: &b, AI: &ai}
	return New(cfg, st, nil, dep, chk, nil), dep, chk, st
}

// failFirst makes the first k deploys of version v fail, then succeed.
func failFirst(dep *fakeDeployer, v string, k int) {
	dep.failVersion(v)
	n := 0
	dep.onDeploy = func(_ context.Context, _ deployer.Target, version string) {
		if version != v {
			return
		}
		n++
		if n > k {
			dep.mu.Lock()
			delete(dep.failVer, v)
			dep.mu.Unlock()
		}
	}
}

func TestGoAround_SeedLandsOnSecondAttempt(t *testing.T) {
	p, dep, _, _ := goAroundHarness(t, 2, false)
	failFirst(dep, "v1", 1)
	res, err := p.Seed(context.Background(), testApp, "int", "v1")
	if err != nil || !res.Success {
		t.Fatalf("seed = %+v, %v; want success after a go-around", res, err)
	}
	if dep.deployCount() != 2 || !strings.Contains(res.Message, "after 1 go-around") {
		t.Fatalf("deploys = %d, message %q", dep.deployCount(), res.Message)
	}
}

func TestGoAround_OffByDefault(t *testing.T) {
	p, dep, _, _ := newHarness(t, 0)
	failFirst(dep, "v1", 1)
	res, _ := p.Seed(context.Background(), testApp, "int", "v1")
	if res.Success || dep.deployCount() != 1 {
		t.Fatalf("without a policy: success=%t deploys=%d, want one failed attempt", res.Success, dep.deployCount())
	}
}

func TestGoAround_AllAttemptsFail(t *testing.T) {
	p, dep, _, st := goAroundHarness(t, 2, false)
	dep.failVersion("v1")
	res, err := p.Seed(context.Background(), testApp, "int", "v1")
	if err != nil || res.Success {
		t.Fatalf("seed = %+v, %v; want a failure", res, err)
	}
	if dep.deployCount() != 3 || !strings.Contains(res.Message, "all 2 go-arounds failed") {
		t.Fatalf("deploys = %d (want 3), message %q", dep.deployCount(), res.Message)
	}
	hist, _ := st.ListHistory(context.Background(), testApp)
	if len(hist) != 3 {
		t.Fatalf("history has %d entries, want every attempt recorded (3)", len(hist))
	}
}

func TestGoAround_PromoteRollsBackThenLands(t *testing.T) {
	p, dep, chk, _ := goAroundHarness(t, 1, false)
	mustSeed(t, p, "int", "v1")
	mustSeed(t, p, "test", "v0")
	if _, err := p.seedOnce(context.Background(), testApp, "int", "v2"); err != nil {
		t.Fatal(err)
	}
	chk.markUnhealthy(testApp, "test", "v2")
	// The first promote fails health and rolls back to v0; v2 is healthy by
	// the time the go-around deploys it again.
	deploysToTest := 0
	dep.onDeploy = func(_ context.Context, tg deployer.Target, v string) {
		if tg.Ring == "test" && v == "v2" {
			deploysToTest++
			if deploysToTest == 2 {
				chk.mu.Lock()
				delete(chk.unhealthy, key(testApp, "test")+"|v2")
				chk.mu.Unlock()
			}
		}
	}
	res, err := p.Promote(context.Background(), testApp, "int")
	if err != nil || !res.Success || res.Ring != "test" || res.Version != "v2" {
		t.Fatalf("promote = %+v, %v; want v2 healthy in test after a go-around", res, err)
	}
	if deploysToTest != 2 {
		t.Fatalf("v2 deployed to test %d times, want 2", deploysToTest)
	}
}

func TestGoAround_GateErrorsNeverGoAround(t *testing.T) {
	p, dep, _, _ := goAroundHarness(t, 3, false)
	if _, err := p.Promote(context.Background(), testApp, "int"); err == nil {
		t.Fatal("promote with nothing in int must fail as a precondition")
	}
	if dep.deployCount() != 0 {
		t.Fatalf("a precondition error must not deploy (got %d deploys)", dep.deployCount())
	}
}

func TestGoAroundRule(t *testing.T) {
	cases := []struct {
		msg  string
		want Remedy
		hard bool
	}{
		{"deploy failed: manifest unknown for repo/web:v9", RemedyStop, true},
		{"deploy failed: image repo/web:v9 not found", RemedyStop, true},
		{"deploy failed: 403 forbidden", RemedyStop, true},
		{"blocked by security: 1 critical CVE", RemedyStop, true},
		{"deploy failed: 429 too many requests from the registry", RemedyWait, false},
		{"deploy failed: context deadline exceeded", RemedyWait, false},
		{"health check failed after retries: unexpected status 404 not found", RemedyPatient, false},
		{"health check failed after retries: connection refused", RemedyPatient, false},
		{"deploy failed: something odd", RemedyRetry, false},
	}
	for _, c := range cases {
		got := goAroundRule(c.msg)
		if got.Remedy != c.want || got.Hard != c.hard {
			t.Errorf("goAroundRule(%q) = %s hard=%t, want %s hard=%t", c.msg, got.Remedy, got.Hard, c.want, c.hard)
		}
	}
}

func TestGoAround_AIChoosesTheRemedyButNotOverAHardStop(t *testing.T) {
	p, dep, _, _ := goAroundHarness(t, 3, true)
	f := &fakeLLM{answer: `{"remedy":"stop","wait_seconds":0,"reason":"crash loop in the new build"}`}
	p.SetCrew([]AIAgent{{Name: "captain", Provider: f, ProviderName: "fake", Fixer: true}})
	dep.failVersion("v1")
	res, _ := p.Seed(context.Background(), testApp, "int", "v1")
	if dep.deployCount() != 1 || !strings.Contains(res.Message, "crash loop in the new build") {
		t.Fatalf("AI stop: deploys = %d, message %q", dep.deployCount(), res.Message)
	}

	// The AI may not turn a hard stop into another try.
	plan := p.planGoAround(context.Background(), testApp, Result{Message: "deploy failed: manifest unknown"}, 1, p.GoAroundPolicy(testApp))
	if plan.Remedy != RemedyStop || plan.By != "rules" {
		t.Fatalf("hard stop plan = %+v, want the rule's stop", plan)
	}

	// An unusable answer falls back to the rules.
	f.answer = `{"remedy":"delete the cluster"}`
	plan = p.planGoAround(context.Background(), testApp, Result{Message: "deploy failed: something odd"}, 1, p.GoAroundPolicy(testApp))
	if plan.Remedy != RemedyRetry || plan.By != "rules" {
		t.Fatalf("unusable AI answer: plan = %+v, want the rule's retry", plan)
	}
}

func TestGoAround_PatientDoublesHealthAttempts(t *testing.T) {
	p, _, chk, _ := goAroundHarness(t, 1, false)
	p.retryCount = 1 // two checks per attempt normally
	chk.markUnhealthy(testApp, "int", "v1")
	ctx := withHealthPatience(context.Background(), 2)
	_, _ = p.seedOnce(ctx, testApp, "int", "v1")
	if got := chk.checkCount(testApp, "int"); got != 4 {
		t.Fatalf("health checks with patience 2 = %d, want 4", got)
	}
}

// stepRecorder is a Reporter that keeps every step, like the API's job.
type stepRecorder struct {
	mu    sync.Mutex
	steps []recStep
}
type recStep struct{ id, title, status string }

func (r *stepRecorder) StartStep(id, title string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps = append(r.steps, recStep{id: id, title: title, status: StepRunning})
}
func (r *stepRecorder) Log(string) {}
func (r *stepRecorder) FinishStep(status, _ string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := len(r.steps); n > 0 {
		r.steps[n-1].status = status
	}
}

// Every go-around step must be finished, landed or not: the reporter finishes
// the newest step, so a go-around step left open would spin in the console.
func TestGoAround_LeavesNoStepRunning(t *testing.T) {
	for _, landK := range []int{1, 99} {
		p, dep, _, _ := goAroundHarness(t, 2, false)
		failFirst(dep, "v1", landK)
		rec := &stepRecorder{}
		_, _ = p.Seed(WithReporter(context.Background(), rec), testApp, "int", "v1")
		goArounds := 0
		for _, s := range rec.steps {
			if s.status == StepRunning {
				t.Errorf("fail %d: step %q (%s) left running", landK, s.title, s.id)
			}
			if s.id == "go-around" {
				goArounds++
			}
		}
		if goArounds == 0 {
			t.Errorf("fail %d: no go-around steps reported", landK)
		}
	}
}
