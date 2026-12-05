package promoter

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/llm"
	"github.com/example/ring-promoter/internal/store"
)

type fakeLLM struct {
	answer string
	err    error
	calls  atomic.Int32
}

func (f *fakeLLM) Name() string { return "fake" }
func (f *fakeLLM) Complete(context.Context, llm.Request) (llm.Response, error) {
	f.calls.Add(1)
	if f.err != nil {
		return llm.Response{}, f.err
	}
	return llm.Response{Text: f.answer}, nil
}

func crewHarness(t *testing.T, mode, answer string) (*Promoter, *fakeLLM) {
	t.Helper()
	dep := newFakeDeployer()
	cfg := testConfig(0)
	cfg.Apps[0].FlightMode = mode
	p := New(cfg, store.NewMemory(), nil, dep, newScriptedChecker(dep), nil)
	f := &fakeLLM{answer: answer}
	p.SetCrew([]AIAgent{{Name: "captain", Provider: f, ProviderName: "fake"}})
	return p, f
}

const noGo = `{"verdict":"no_go","confidence":0.9,"reasoning":"critical CVE","blockers":["CVE-1"],"fixes":["bump lib"]}`
const goAns = "```json\n{\"verdict\":\"go\",\"confidence\":0.8,\"reasoning\":\"clean\"}\n```"

func TestPilotNeverConsultsCrew(t *testing.T) {
	p, f := crewHarness(t, config.FlightPilot, noGo)
	mustSeed(t, p, "int", "v1")
	if _, err := p.Promote(context.Background(), testApp, "int"); err != nil {
		t.Fatalf("pilot must not block: %v", err)
	}
	if f.calls.Load() != 0 {
		t.Fatalf("pilot consulted the crew %d times", f.calls.Load())
	}
}

func TestCopilotBlocksUntilOverridden(t *testing.T) {
	p, f := crewHarness(t, config.FlightPilot, noGo)
	ctx := context.Background()
	mustSeed(t, p, "acc", "v1") // seeds are deploys too: seed under pilot
	if err := p.SetFlightMode(ctx, testApp, config.FlightCoPilot); err != nil {
		t.Fatal(err)
	}
	// acc → prod is a guarded hop, where a crew no-go blocks.
	if _, err := p.Promote(ctx, testApp, "acc"); !errors.Is(err, ErrAICheckpoint) {
		t.Fatalf("want ErrAICheckpoint, got %v", err)
	}
	if _, err := p.Promote(WithGateInputs(ctx, GateInputs{OverrideAI: true}), testApp, "acc"); !errors.Is(err, ErrAIOverrideReason) {
		t.Fatalf("override without reason: %v", err)
	}
	res, err := p.Promote(WithGateInputs(ctx, GateInputs{OverrideAI: true, OverrideReason: "false positive, CVE not reachable"}), testApp, "acc")
	if err != nil || !res.Success {
		t.Fatalf("override should pass: %v %+v", err, res)
	}
	// reviews are cached per hop, so the crew answered once
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("crew called %d times, want 1 (cached)", n)
	}
}

// Autopilot carries a healthy landing onward while the crew says go, but
// never into production.
func TestAutopilotChainsButStopsBeforeProd(t *testing.T) {
	p, _ := crewHarness(t, config.FlightAutoPilot, goAns)
	mustSeed(t, p, "int", "v1")
	res, err := p.Promote(context.Background(), testApp, "int")
	if err != nil || !res.Success {
		t.Fatalf("promote: %v %+v", err, res)
	}
	if res.Ring != "acc" {
		t.Fatalf("autopilot stopped at %s, want acc (one short of prod)", res.Ring)
	}
}

func TestUnavailableProviderNeverBlocks(t *testing.T) {
	p, f := crewHarness(t, config.FlightAutoPilot, "")
	f.err = llm.ErrUnavailable
	mustSeed(t, p, "int", "v1")
	if _, err := p.Promote(context.Background(), testApp, "int"); err != nil {
		t.Fatalf("an unavailable model must not block: %v", err)
	}
}

func TestBlockersLearnedFromHistory(t *testing.T) {
	// the fixer answers with steps as a list, as real models often do
	p, _ := crewHarness(t, config.FlightPilot, `{"root_cause":"race with rollout","fix":["add readinessProbe","wait for rollout"],"patch":"+readinessProbe","prevention":"lint","checkpoint":"replicas gate"}`)
	ctx := context.Background()
	for i, v := range []string{"v1.2.3", "v1.2.4", "v1.2.5"} {
		p.record(ctx, testApp, "test", store.ActionPromote, "v0", v, store.ResultFailure,
			"health check failed: unhealthy: web/test running "+v+" after 3 attempts")
		_ = i
	}
	p.record(ctx, testApp, "prod", store.ActionPromote, "v0", "v9", store.ResultFailure, "maintenance window closed")
	bl, err := p.Blockers(ctx, testApp)
	if err != nil {
		t.Fatal(err)
	}
	if len(bl) != 2 || bl[0].Count != 3 || bl[0].Category != "health" || bl[0].Resolved {
		t.Fatalf("blockers %+v", bl)
	}
	if bl[1].Category != "policy" {
		t.Fatalf("category %q", bl[1].Category)
	}

	fix, err := p.RequestFix(ctx, testApp, bl[0].ID)
	if err != nil || fix.Status != "running" {
		t.Fatalf("fix %+v %v", fix, err)
	}
	if _, err := p.RequestFix(ctx, testApp, "nope"); !errors.Is(err, ErrBlockerNotFound) {
		t.Fatalf("unknown blocker: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		bl, _ = p.Blockers(ctx, testApp)
		if bl[0].Fix != nil && bl[0].Fix.Status != "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bl[0].Fix == nil || bl[0].Fix.Status != "done" || !strings.Contains(bl[0].Fix.Fix, "1. add readinessProbe") {
		t.Fatalf("fix did not finish: %+v", bl[0].Fix)
	}
}

func TestDeliveryMetrics(t *testing.T) {
	p, _ := crewHarness(t, config.FlightPilot, goAns)
	ctx := context.Background()
	mustSeed(t, p, "int", "v1")
	mustSeed(t, p, "prod", "v1")
	d, err := p.Delivery(ctx, testApp)
	if err != nil || d.Ring != "prod" || d.DeploysPerWeek <= 0 || d.LeadTimeHours < 0 {
		t.Fatalf("dora %+v %v", d, err)
	}
}

func TestSetFlightMode(t *testing.T) {
	p, _ := crewHarness(t, "", goAns)
	if m, src := p.FlightMode(testApp); m != config.FlightPilot || src != "config" {
		t.Fatalf("default %s/%s", m, src)
	}
	if err := p.SetFlightMode(context.Background(), testApp, "warp"); !errors.Is(err, ErrInvalidFlightMode) {
		t.Fatalf("invalid mode: %v", err)
	}
	if err := p.SetFlightMode(context.Background(), testApp, config.FlightCoPilot); err != nil {
		t.Fatal(err)
	}
	if m, src := p.FlightMode(testApp); m != config.FlightCoPilot || src != "runtime" {
		t.Fatalf("after set %s/%s", m, src)
	}
}

// A checkpoint refusal (no deploy, no history) is still learned as a blocker.
func TestRefusalsAreLearned(t *testing.T) {
	p, _ := crewHarness(t, config.FlightPilot, goAns)
	p.cfg.SecurityPolicy = &config.SecurityPolicy{Rings: []string{"test"}, Require: []string{"sast"}}
	mustSeed(t, p, "int", "v1")
	for i := 0; i < 2; i++ {
		if _, err := p.Promote(context.Background(), testApp, "int"); !errors.Is(err, ErrSecurityScanMissing) {
			t.Fatalf("want scan missing, got %v", err)
		}
	}
	bl, _ := p.Blockers(context.Background(), testApp)
	if len(bl) != 1 || bl[0].Category != "security" || bl[0].Count != 1 {
		t.Fatalf("blockers %+v (duplicate refusals within a minute collapse)", bl)
	}
}

// The pre-check runs inside the HTTP request: it must never wait on a model.
func TestValidateDoesNotCallModels(t *testing.T) {
	p, f := crewHarness(t, config.FlightPilot, noGo)
	mustSeed(t, p, "acc", "v1")
	_ = p.SetFlightMode(context.Background(), testApp, config.FlightCoPilot)
	if err := p.ValidatePromote(context.Background(), testApp, "acc"); err != nil {
		t.Fatalf("pre-check without a cached review must pass through: %v", err)
	}
	if n := f.calls.Load(); n != 0 {
		t.Fatalf("pre-check called the model %d times", n)
	}
	// With a fresh cached no-go (e.g. from Ask the crew) the pre-check refuses fast.
	if _, err := p.ReviewHop(context.Background(), testApp, "prod", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := p.ValidatePromote(context.Background(), testApp, "acc"); !errors.Is(err, ErrAICheckpoint) {
		t.Fatalf("cached no-go should refuse in the pre-check, got %v", err)
	}
}

// On early rings only a leaked secret lets the crew block; guarded rings keep
// every no-go.
func TestEarlyRingCalibration(t *testing.T) {
	p, f := crewHarness(t, config.FlightCoPilot, noGo) // blockers: CVE-1
	ctx := context.Background()
	if rev, _ := p.ReviewHop(ctx, testApp, "int", "v1"); rev.Verdict != "check" {
		t.Fatalf("int: CVE no-go should downgrade to check, got %s", rev.Verdict)
	}
	if rev, _ := p.ReviewHop(ctx, testApp, "acc", "v1"); rev.Verdict != "no_go" {
		t.Fatalf("acc: no-go must stand, got %s", rev.Verdict)
	}
	f.answer = `{"verdict":"no_go","confidence":0.9,"reasoning":"key in repo","blockers":["AWS secret key committed"]}`
	if rev, _ := p.ReviewHop(ctx, testApp, "int", "v2"); rev.Verdict != "no_go" {
		t.Fatalf("int: leaked secret must still block, got %s", rev.Verdict)
	}
}

func TestFixerRejectsTemplateEcho(t *testing.T) {
	p, f := crewHarness(t, config.FlightPilot, `{"root_cause":"x","fix":"step-by-step","patch":"unified diff or config snippet","prevention":"","checkpoint":""}`)
	ctx := context.Background()
	p.record(ctx, testApp, "test", store.ActionPromote, "v0", "v1", store.ResultFailure, "health check failed")
	bl, _ := p.Blockers(ctx, testApp)
	if _, err := p.RequestFix(ctx, testApp, bl[0].ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		bl, _ = p.Blockers(ctx, testApp)
		if bl[0].Fix.Status != "running" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if bl[0].Fix.Status != "failed" {
		t.Fatalf("template echo should fail the fix, got %+v", bl[0].Fix)
	}
	_ = f
}

// A missing or stale secrets scan is a process gap: on an early ring it is a
// check. Only evidence of an actual leak keeps the no-go.
func TestEarlyRingLeakNeedsEvidence(t *testing.T) {
	for blocker, keep := range map[string]bool{
		"missing secrets scan (gitleaks)":                 false,
		"secrets scan not run for this version":           false,
		"secrets scan older than max_age":                 false,
		"gitleaks found 1 critical secret in config.yaml": true,
		"AWS access key hardcoded in upstreams.yaml":      true,
		"1 critical secret, 0 waived":                     true,
		"leaked credential in git history":                true,
		"26 critical CVEs in the base image":              false,
	} {
		v := AgentVerdict{Verdict: "no_go", Blockers: []string{blocker}}
		calibrateEarly(&v)
		if got := v.Verdict == "no_go"; got != keep {
			t.Errorf("%q: kept no-go = %v, want %v", blocker, got, keep)
		}
	}
}
