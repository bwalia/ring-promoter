package config

import (
	"strings"
	"testing"
	"time"
)

func TestMissionsLoadAndDefaults(t *testing.T) {
	t.Setenv("RP_API_TOKEN", "tok")
	cfg, err := Load(writeConfig(t, `
missions: { interval: 2m, auto_suggest: false }
apps:
  - name: web
    rings:
      int:  { namespace: a, deployment: web, container: web, image: repo/web, health_url: "http://x/health" }
      prod: { namespace: b, deployment: web, container: web, image: repo/web, health_url: "http://y/health" }
    missions:
      - { name: Fast checkout, metric: latency_p95_ms, target: 300 }
      - { name: Ship often, metric: deploys_per_week, ring: int, target: 5 }
      - { id: accessibility, name: A11y, metric: a11y_issues, target: 0, url: "https://shop.example/" }
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Missions.IntervalOr() != 2*time.Minute || cfg.Missions.AutoSuggestOn() || !cfg.Missions.DefaultsOn() {
		t.Fatalf("settings = %+v", cfg.Missions)
	}
	a := cfg.Apps[0]
	m := a.Missions[0].Normalise(a)
	if m.ID != "fast-checkout" || m.Ring != "prod" {
		t.Fatalf("normalised = %+v", m)
	}
	if d := a.Missions[1].Normalise(a); d.Ring != "" {
		t.Fatalf("app-wide metric kept ring %q", d.Ring)
	}
}

func TestMissionsRejectBadConfig(t *testing.T) {
	t.Setenv("RP_API_TOKEN", "tok")
	for name, tc := range map[string]struct{ mission, want string }{
		"metric":    {`{ name: X, metric: happiness, target: 1 }`, "metric"},
		"ring":      {`{ name: X, metric: uptime_pct, ring: prod, target: 99 }`, "ring"},
		"percent":   {`{ name: X, metric: uptime_pct, target: 120 }`, "out of range"},
		"url":       {`{ name: X, metric: uptime_pct, target: 99, url: "https://x/" }`, "url only applies"},
		"badurl":    {`{ name: X, metric: a11y_issues, target: 0, url: "ftp://x" }`, "not an absolute"},
		"duplicate": {"{ name: X, metric: uptime_pct, target: 99 }\n      - { name: x, metric: uptime_pct, target: 98 }", "two missions"},
	} {
		_, err := Load(writeConfig(t, `
apps:
  - name: web
    rings:
      int: { namespace: a, deployment: web, container: web, image: repo/web, health_url: "http://x/health" }
    missions:
      - `+tc.mission+"\n"))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}
