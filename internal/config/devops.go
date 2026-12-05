package config

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/ring"
)

// The seven levels of DevOps maturity Ring Promoter tracks per application.
// Most are inferred from config the app already has (rings, deployer, health
// URLs, scans); the blocks in this file fill the gaps that cannot be inferred:
// where the source lives (level 1), the infrastructure-as-code behind the
// rings (level 4) and the reliability target the error budget is measured
// against (level 7). Observability (level 6) is the built-in prober.

// IaC tools an app may declare.
var IaCTools = []string{"terraform", "opentofu", "pulumi", "crossplane", "helm", "ansible", "cloudformation", "other"}

// IaCConfig records the infrastructure-as-code that builds an app's rings —
// the rings can be rebuilt from code. Ring Promoter does not
// run it; it tracks that it exists, links to it, and expects an `iac` scan.
type IaCConfig struct {
	// Tool is one of IaCTools. Default "terraform".
	Tool string `yaml:"tool"`
	// Repo is the http(s) URL of the repository holding the code.
	Repo string `yaml:"repo"`
	// Path is the directory inside Repo (e.g. "infra/envs").
	Path string `yaml:"path"`
	// StateBackend names where state lives (e.g. "s3", "gcs", "tfc").
	StateBackend string `yaml:"state_backend"`
	// Workspaces maps a ring to its workspace/stack name (optional).
	Workspaces map[string]string `yaml:"workspaces"`
}

// ToolOr returns Tool, defaulting to "terraform".
func (c *IaCConfig) ToolOr() string {
	if c == nil || c.Tool == "" {
		return "terraform"
	}
	return c.Tool
}

// SLOConfig is an app's reliability target and the error budget derived from
// it. A 99.9% target over 30 days allows ~43 minutes of downtime: that is the
// budget. While budget remains, releases flow; once spent, reliability work
// comes before new releases.
type SLOConfig struct {
	// Target is the availability objective in percent, e.g. 99.9.
	Target float64 `yaml:"target"`
	// Window is the rolling window the budget covers. Default 30d (720h).
	Window Duration `yaml:"window"`
	// Rings are the rings whose availability counts. Default: the last
	// (production) ring the app configures.
	Rings []string `yaml:"rings"`
	// LatencyMs, when set, also counts a probe slower than this as bad.
	LatencyMs int `yaml:"latency_ms"`
	// Enforce turns the budget into a promotion checkpoint: while the budget
	// of the target ring is exhausted, promotions and seeds into it are
	// refused (409). Rollbacks are never blocked.
	Enforce bool `yaml:"enforce"`
}

// WindowOr returns the budget window, default 30 days.
func (s *SLOConfig) WindowOr() time.Duration {
	if s == nil || s.Window <= 0 {
		return 30 * 24 * time.Hour
	}
	return s.Window.Std()
}

// RingsFor returns the rings the SLO covers for app a.
func (s *SLOConfig) RingsFor(a AppConfig) []string {
	if s == nil {
		return nil
	}
	if len(s.Rings) > 0 {
		return s.Rings
	}
	all := ring.All()
	for i := len(all) - 1; i >= 0; i-- {
		if _, ok := a.Rings[all[i].Name]; ok {
			return []string{all[i].Name}
		}
	}
	return nil
}

// Covers reports whether the SLO counts ringName.
func (s *SLOConfig) Covers(a AppConfig, ringName string) bool {
	return slices.Contains(s.RingsFor(a), ringName)
}

// ObservabilityConfig configures the built-in prober that watches every
// configured ring's health URL continuously (not only during a deploy), so the
// console can show uptime, latency against its normal baseline, and the error
// budget burn.
type ObservabilityConfig struct {
	// Disabled turns the prober off.
	Disabled bool `yaml:"disabled"`
	// ProbeInterval is how often each ring is probed. Default 30s.
	ProbeInterval Duration `yaml:"probe_interval"`
	// Retention is how many samples are kept per ring. Default 2880 (one day
	// at 30s). Samples live in memory; the budget reports how much of its
	// window the samples cover.
	Retention int `yaml:"retention"`
}

// IntervalOr returns the probe interval, default 30s.
func (o ObservabilityConfig) IntervalOr() time.Duration {
	if o.ProbeInterval <= 0 {
		return 30 * time.Second
	}
	return o.ProbeInterval.Std()
}

// RetentionOr returns the per-ring sample retention, default 2880.
func (o ObservabilityConfig) RetentionOr() int {
	if o.Retention <= 0 {
		return 2880
	}
	return o.Retention
}

func validHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// validateDevOps checks the app's source_repo, iac and slo blocks.
func validateDevOps(a AppConfig) error {
	if a.SourceRepo != "" && !validHTTPURL(a.SourceRepo) {
		return fmt.Errorf("application %q source_repo %q is not an absolute http(s) URL", a.Name, a.SourceRepo)
	}
	if c := a.IaC; c != nil {
		if !slices.Contains(IaCTools, c.ToolOr()) {
			return fmt.Errorf("application %q iac tool %q is unknown (want one of %s)", a.Name, c.Tool, strings.Join(IaCTools, ", "))
		}
		if c.Repo != "" && !validHTTPURL(c.Repo) {
			return fmt.Errorf("application %q iac repo %q is not an absolute http(s) URL", a.Name, c.Repo)
		}
		for r := range c.Workspaces {
			if !ring.IsValid(r) {
				return fmt.Errorf("application %q iac workspaces reference unknown ring %q", a.Name, r)
			}
		}
	}
	if s := a.SLO; s != nil {
		if s.Target <= 0 || s.Target >= 100 {
			return fmt.Errorf("application %q slo target %v must be between 0 and 100 (exclusive), e.g. 99.9", a.Name, s.Target)
		}
		if s.Window < 0 {
			return fmt.Errorf("application %q slo window must not be negative", a.Name)
		}
		if s.LatencyMs < 0 {
			return fmt.Errorf("application %q slo latency_ms must not be negative", a.Name)
		}
		for _, r := range s.Rings {
			if !ring.IsValid(r) {
				return fmt.Errorf("application %q slo references unknown ring %q", a.Name, r)
			}
			if _, ok := a.Rings[r]; !ok {
				return fmt.Errorf("application %q slo covers ring %q, which the app does not configure", a.Name, r)
			}
		}
	}
	return nil
}
