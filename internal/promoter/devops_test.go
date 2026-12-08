package promoter

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/observe"
	"github.com/example/ring-promoter/internal/store"
)

func devopsHarness(t *testing.T, slo *config.SLOConfig) (*Promoter, *observe.Store, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	dep := newFakeDeployer()
	cfg := testConfig(0)
	cfg.Apps[0].SLO = slo
	p := New(cfg, store.NewMemory(), nil, dep, newScriptedChecker(dep), nil)
	p.now = func() time.Time { return now }
	obs := observe.NewStore(1000)
	p.SetObserver(obs, time.Minute)
	return p, obs, now
}

func addSamples(obs *observe.Store, ringName string, now time.Time, n int, up bool) {
	for i := n; i > 0; i-- {
		obs.Add(testApp, ringName, observe.Sample{At: now.Add(-time.Duration(i) * time.Minute), Up: up, LatencyMs: 20})
	}
}

// An enforced SLO blocks promotion into its ring once the budget is spent,
// and lets it through while budget remains. Rollbacks are never blocked.
func TestErrorBudgetCheckpoint(t *testing.T) {
	p, obs, now := devopsHarness(t, &config.SLOConfig{Target: 99, Window: config.Duration(time.Hour), Enforce: true})
	ctx := context.Background()
	mustSeed(t, p, "acc", "v1")
	mustSeed(t, p, "prod", "v0")

	addSamples(obs, "prod", now, 30, true)
	if _, err := p.Promote(ctx, testApp, "acc"); err != nil {
		t.Fatalf("budget left: promote should pass, got %v", err)
	}

	// 1% of an hour is 36s: two bad minutes spend it.
	addSamples(obs, "prod", now, 2, false)
	if _, err := p.Promote(ctx, testApp, "acc"); !errors.Is(err, ErrErrorBudgetExhausted) {
		t.Fatalf("want ErrErrorBudgetExhausted, got %v", err)
	}
	if _, err := p.Rollback(ctx, testApp, "prod"); err != nil {
		t.Fatalf("rollback must not be blocked by the budget: %v", err)
	}
}

// Without enforce, the budget is advisory only.
func TestErrorBudgetAdvisory(t *testing.T) {
	p, obs, now := devopsHarness(t, &config.SLOConfig{Target: 99, Window: config.Duration(time.Hour)})
	mustSeed(t, p, "acc", "v1")
	addSamples(obs, "prod", now, 10, false)
	if _, err := p.Promote(context.Background(), testApp, "acc"); err != nil {
		t.Fatalf("advisory SLO must not block: %v", err)
	}
}

func TestDevOpsLevels(t *testing.T) {
	p, obs, now := devopsHarness(t, nil)
	addSamples(obs, "prod", now, 5, true)
	v, err := p.DevOps(context.Background(), testApp)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Levels) != 7 {
		t.Fatalf("want 7 levels, got %d", len(v.Levels))
	}
	byID := map[string]Level{}
	for _, l := range v.Levels {
		byID[l.ID] = l
	}
	if byID["terraform"].Status != LevelMissing || byID["error-budget"].Status != LevelMissing {
		t.Fatalf("unconfigured iac/slo should be missing: %+v %+v", byID["terraform"].Status, byID["error-budget"].Status)
	}
	if byID["docker"].Status == LevelMissing {
		t.Fatalf("images are configured, docker should not be missing")
	}
	if byID["metrics"].Status == LevelMissing {
		t.Fatalf("rings are probed, metrics should not be missing")
	}

	cfg := p.cfg
	cfg.Apps[0].IaC = &config.IaCConfig{Tool: "terraform"}
	cfg.Apps[0].SLO = &config.SLOConfig{Target: 99.9, Enforce: true}
	v, _ = p.DevOps(context.Background(), testApp)
	if v.Levels[3].Status == LevelMissing || v.Levels[6].Status != LevelDone {
		t.Fatalf("iac/slo declared: %s / %s", v.Levels[3].Status, v.Levels[6].Status)
	}
	if v.Score <= 0 || v.Score > 100 {
		t.Fatalf("score %d", v.Score)
	}
}

func TestObservabilityView(t *testing.T) {
	p, obs, now := devopsHarness(t, &config.SLOConfig{Target: 99.9})
	addSamples(obs, "prod", now, 10, true)
	o, err := p.Observability(context.Background(), testApp)
	if err != nil {
		t.Fatal(err)
	}
	var prod *RingObservability
	for i := range o.Rings {
		if o.Rings[i].Ring.Name == "prod" {
			prod = &o.Rings[i]
		}
	}
	if prod == nil || prod.Stats.Samples != 10 || prod.Budget == nil || prod.Budget.Status != "healthy" {
		t.Fatalf("prod observability %+v", prod)
	}
	if o.Rings[0].Budget != nil {
		t.Fatalf("int is not covered by the default SLO rings")
	}
}

// Checkpoints judge the release on the belt (the first ring's version), not
// whichever version was re-scanned last: the nightly run re-scans older
// versions still deployed further along, after the candidate.
func TestDevOpsCheckpointsJudgeCandidate(t *testing.T) {
	scans := []store.SecurityScan{
		{Kind: config.ScanContainer, Scanner: "grype", Version: "v2", ScannedAt: time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)},
		{Kind: config.ScanContainer, Scanner: "grype", Version: "v1", Critical: 26, High: 112, ScannedAt: time.Date(2026, 12, 8, 20, 5, 0, 0, time.UTC)},
	}
	if st, d := scanStatus(scans, config.ScanContainer, "v2"); st != "pass" || !strings.Contains(d, "on v2") {
		t.Fatalf("candidate v2 is clean: got %s %q", st, d)
	}
	// No scan of the candidate yet: the newest scan of any version stands in.
	if st, d := scanStatus(scans, config.ScanContainer, "v3"); st != "fail" || !strings.Contains(d, "on v1") {
		t.Fatalf("fallback to newest: got %s %q", st, d)
	}
	if st, _ := scanStatus(scans, config.ScanSAST, "v2"); st != "missing" {
		t.Fatalf("no sast scan: got %s", st)
	}
}
