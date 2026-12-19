package promoter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/observe"
	"github.com/example/ring-promoter/internal/store"
)

func TestMissionStatus(t *testing.T) {
	lat, _ := config.MissionMetricByID(config.MetricLatencyP95)
	up, _ := config.MissionMetricByID(config.MetricUptime)
	crit, _ := config.MissionMetricByID(config.MetricSecurityCrit)
	cases := []struct {
		mm        config.MissionMetric
		v, target float64
		want      string
	}{
		{lat, 700, 800, MissionMet},
		{lat, 850, 800, MissionAtRisk},
		{lat, 1200, 800, MissionMissed},
		{crit, 0, 0, MissionMet},
		{crit, 1, 0, MissionMissed},
		{up, 99.95, 99.9, MissionMet},
		{up, 99.85, 99.9, MissionAtRisk},
		{up, 98, 99.9, MissionMissed},
	}
	for _, c := range cases {
		if got := missionStatus(c.mm, c.v, c.target); got != c.want {
			t.Errorf("%s %g vs %g = %s, want %s", c.mm.ID, c.v, c.target, got, c.want)
		}
	}
}

// missionHarness: a promoter with the prober store, a fixed clock and a crew.
func missionHarness(t *testing.T, answer string) (*Promoter, *observe.Store, *fakeLLM, *time.Time) {
	t.Helper()
	dep := newFakeDeployer()
	p := New(testConfig(0), store.NewMemory(), nil, dep, newScriptedChecker(dep), nil)
	obs := observe.NewStore(1000)
	p.SetObserver(obs, 30*time.Second)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	p.now = func() time.Time { return now }
	f := &fakeLLM{answer: answer}
	p.SetCrew([]AIAgent{{Name: "captain", Provider: f, ProviderName: "fake", Fixer: true}})
	return p, obs, f, &now
}

func addProbes(obs *observe.Store, ring string, now time.Time, n int, latency int64) {
	for i := n; i > 0; i-- {
		obs.Add(testApp, ring, observe.Sample{At: now.Add(-time.Duration(i) * 30 * time.Second), Up: true, LatencyMs: latency})
	}
}

func findMission(t *testing.T, p *Promoter, id string) Mission {
	t.Helper()
	m, err := p.Mission(context.Background(), testApp, id)
	if err != nil {
		t.Fatalf("mission %s: %v", id, err)
	}
	return m
}

const suggestAns = `{"summary":"p95 doubled after v2","suggestions":[{"title":"Cache the product query","evidence":"latency rose from 100 to 2000 ms after v2","solutions":[{"title":"Add a read-through cache","approach":"cache for 60s","tradeoffs":"stale prices for a minute","impact":"High","scope":"small","risk":"low"},{"title":"Index the table","approach":"add index","tradeoffs":"migration","impact":"medium","scope":"medium","risk":"medium"}]}]}`

func TestBuiltinMissions(t *testing.T) {
	p, obs, _, now := missionHarness(t, suggestAns)
	addProbes(obs, "prod", *now, 20, 120)
	p.MissionsRound(context.Background())
	ms, err := p.Missions(context.Background(), testApp)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]Mission{}
	for _, m := range ms {
		ids[m.ID] = m
		if m.Source != SourceBuiltin {
			t.Errorf("%s source %s", m.ID, m.Source)
		}
	}
	if _, ok := ids["accessibility"]; ok {
		t.Error("accessibility needs an http(s) page; health:// is not one")
	}
	speed := ids["speed"]
	if speed.Status != MissionMet || speed.Value == nil || *speed.Value != 120 || speed.Ring != "prod" || speed.Target != 800 {
		t.Fatalf("speed = %+v", speed)
	}
	if sec := ids["security"]; sec.Status != MissionNoData {
		t.Fatalf("security with nothing deployed = %s (%s)", sec.Status, sec.Detail)
	}
}

func TestMissedMissionAsksTheCrew(t *testing.T) {
	p, obs, f, now := missionHarness(t, suggestAns)
	ctx := context.Background()
	addProbes(obs, "prod", *now, 20, 100)
	p.MissionsRound(ctx)
	if m := findMission(t, p, "speed"); m.Status != MissionMet {
		t.Fatalf("want met first, got %s", m.Status)
	}
	if f.calls.Load() != 0 {
		t.Fatal("a met mission must not ask the crew")
	}
	*now = now.Add(10 * time.Minute)
	addProbes(obs, "prod", *now, 60, 2000) // the last half hour is slow
	if _, err := p.EvaluateMissionNow(ctx, testApp, "speed"); err != nil {
		t.Fatal(err)
	}
	var m Mission
	for i := 0; i < 200; i++ {
		m = findMission(t, p, "speed")
		if m.Advice != nil && m.Advice.Status != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if m.Status != MissionMissed {
		t.Fatalf("status %s, want missed", m.Status)
	}
	if m.Advice == nil || m.Advice.Status != "done" || m.Advice.Trigger != "auto" {
		t.Fatalf("advice = %+v", m.Advice)
	}
	s := m.Advice.Suggestions
	if len(s) != 1 || len(s[0].Solutions) != 2 || s[0].Solutions[0].Impact != "high" {
		t.Fatalf("suggestions = %+v", s)
	}
	// A second evaluation inside the gap does not ask again.
	if _, err := p.EvaluateMissionNow(ctx, testApp, "speed"); err != nil {
		t.Fatal(err)
	}
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("crew asked %d times, want 1", n)
	}
	if _, err := p.DismissSuggestion(ctx, testApp, "speed", 0); err != nil {
		t.Fatal(err)
	}
	if m := findMission(t, p, "speed"); !m.Advice.Suggestions[0].Dismissed {
		t.Fatal("dismiss did not stick")
	}
	if _, err := p.DismissSuggestion(ctx, testApp, "speed", 5); !errors.Is(err, ErrNoSuggestion) {
		t.Fatalf("out of range dismiss: %v", err)
	}
}

func TestConsoleMissionLifecycle(t *testing.T) {
	p, _, _, _ := missionHarness(t, suggestAns)
	ctx := context.Background()
	if _, err := p.CreateMission(ctx, testApp, config.MissionConfig{Name: "x", Metric: "nope", Target: 1}); !errors.Is(err, ErrInvalidMission) {
		t.Fatalf("unknown metric: %v", err)
	}
	m, err := p.CreateMission(ctx, testApp, config.MissionConfig{Name: "Ship often", Metric: config.MetricDeploysPerWk, Target: 5})
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "ship-often" || m.Source != SourceConsole || m.Ring != "" {
		t.Fatalf("created %+v", m)
	}
	// Names that collide with a built-in get a suffix.
	sp, err := p.CreateMission(ctx, testApp, config.MissionConfig{Name: "Speed", Metric: config.MetricLatencyP95, Ring: "acc", Target: 300})
	if err != nil || sp.ID != "speed-2" {
		t.Fatalf("collision: %v %+v", err, sp)
	}
	if err := p.DeleteMission(ctx, testApp, "security"); !errors.Is(err, ErrMissionReadOnly) {
		t.Fatalf("delete built-in: %v", err)
	}
	if err := p.DeleteMission(ctx, testApp, "ship-often"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Mission(ctx, testApp, "ship-often"); !errors.Is(err, ErrMissionNotFound) {
		t.Fatalf("deleted mission still there: %v", err)
	}
}

func TestAccessibilityMission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><title>Shop</title></head><body><h1>Shop</h1><img src="a.png"><button></button></body></html>`))
	}))
	defer srv.Close()
	p, _, _, _ := missionHarness(t, suggestAns)
	p.cfg.Apps[0].Missions = []config.MissionConfig{{ID: "accessibility", Name: "A11y", Metric: config.MetricA11yIssues, Target: 0, URL: srv.URL}}
	m, err := p.EvaluateMissionNow(context.Background(), testApp, "accessibility")
	if err != nil {
		t.Fatal(err)
	}
	// image-alt + button-name (critical) + html-has-lang (serious)
	if m.Source != SourceConfig || m.Value == nil || *m.Value != 3 || m.Status != MissionMissed {
		t.Fatalf("a11y mission = %+v (%s)", m, m.Detail)
	}
	if m.Accessibility == nil || len(m.Accessibility.Issues) != 3 {
		t.Fatalf("report = %+v", m.Accessibility)
	}
}

func TestReleaseImpacts(t *testing.T) {
	lat, _ := config.MissionMetricByID(config.MetricLatencyP95)
	t0 := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	ser := []MissionPoint{{t0, 100}, {t0.Add(5 * time.Minute), 110}, {t0.Add(15 * time.Minute), 400}, {t0.Add(25 * time.Minute), 120}}
	hist := []store.HistoryEntry{ // newest first
		{Ring: "prod", Action: store.ActionRollback, ToVersion: "v1", Result: store.ResultSuccess, CreatedAt: t0.Add(20 * time.Minute)},
		{Ring: "acc", Action: store.ActionPromote, ToVersion: "v2", Result: store.ResultSuccess, CreatedAt: t0.Add(9 * time.Minute)},
		{Ring: "prod", Action: store.ActionPromote, ToVersion: "v2", Result: store.ResultSuccess, CreatedAt: t0.Add(10 * time.Minute)},
		{Ring: "prod", Action: store.ActionPromote, ToVersion: "v9", Result: store.ResultFailure, CreatedAt: t0.Add(11 * time.Minute)},
	}
	got := releaseImpacts(config.MissionConfig{Metric: lat.ID, Ring: "prod"}, lat, ser, hist, "prod")
	if len(got) != 2 {
		t.Fatalf("impacts = %+v", got)
	}
	if got[0].Version != "v1" || got[0].Effect != "improved" || got[0].Before != 400 || got[0].After != 120 {
		t.Errorf("rollback impact = %+v", got[0])
	}
	if got[1].Version != "v2" || got[1].Effect != "regressed" || got[1].Before != 110 || got[1].After != 400 {
		t.Errorf("v2 impact = %+v", got[1])
	}
}

func TestDraftMission(t *testing.T) {
	p, _, f, _ := missionHarness(t, `{"name":"Fast checkout","objective":"Checkout answers quickly","metric":"latency_p95_ms","ring":"prod","target":300,"why":"latency is what users feel"}`)
	d, err := p.DraftMission(context.Background(), testApp, "make checkout feel instant")
	if err != nil {
		t.Fatal(err)
	}
	if d.Mission.Metric != config.MetricLatencyP95 || d.Mission.Ring != "prod" || d.Mission.Target != 300 || d.Why == "" {
		t.Fatalf("draft = %+v", d)
	}
	f.answer = `{"name":"x","metric":"made_up","target":1}`
	if _, err := p.DraftMission(context.Background(), testApp, "something"); !errors.Is(err, ErrInvalidMission) {
		t.Fatalf("invalid draft: %v", err)
	}
}

// A mission with no measurements must serialise its series as [], not null:
// the console reads series.length and crashed on null.
func TestMissionSparkEmptyIsNotNil(t *testing.T) {
	if got := missionSpark(nil, 96); got == nil || len(got) != 0 {
		t.Fatalf("missionSpark(nil) = %#v, want empty non-nil slice", got)
	}
}
