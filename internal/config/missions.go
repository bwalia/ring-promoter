package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/ring"
)

// Missions are standing goals for an app: a metric, a ring, and a target the
// AI crew keeps working toward. Ring Promoter measures each mission on an
// interval, marks it met, at risk or missed, shows how every release moved
// it, and asks the crew for evidence-backed suggestions when it slips.

// MissionMetric describes one measurable a mission can target.
type MissionMetric struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Unit  string `json:"unit"`
	// Better is "lower" or "higher".
	Better string `json:"better"`
	// PerRing reports whether the metric is measured on one ring (false =
	// app-wide, e.g. DORA delivery metrics).
	PerRing bool `json:"per_ring"`
	// Default is a sensible starting target.
	Default float64 `json:"default"`
	Help    string  `json:"help"`
}

// Mission metric ids.
const (
	MetricUptime        = "uptime_pct"
	MetricLatencyP95    = "latency_p95_ms"
	MetricErrorBudget   = "error_budget_pct"
	MetricSecurityCrit  = "security_critical"
	MetricSecurityHigh  = "security_high"
	MetricA11yIssues    = "a11y_issues"
	MetricDeploysPerWk  = "deploys_per_week"
	MetricLeadTimeHours = "lead_time_hours"
	MetricChangeFailure = "change_failure_pct"
	MetricMTTRMinutes   = "mttr_minutes"
)

// MissionMetrics is the catalogue, in the order the console offers it.
var MissionMetrics = []MissionMetric{
	{MetricLatencyP95, "p95 latency (last hour)", "ms", "lower", true, 800, "95th percentile of the built-in prober's response time over the last hour."},
	{MetricUptime, "Uptime (last 24h)", "%", "higher", true, 99.9, "Share of successful health probes."},
	{MetricErrorBudget, "Error budget left", "%", "higher", true, 50, "How much of the SLO's error budget is left (needs an slo block)."},
	{MetricSecurityCrit, "Critical vulnerabilities", "", "lower", true, 0, "Critical findings in the scans of the version running in the ring."},
	{MetricSecurityHigh, "High vulnerabilities", "", "lower", true, 0, "High findings in the scans of the version running in the ring."},
	{MetricA11yIssues, "Accessibility issues", "", "lower", true, 0, "Critical and serious WCAG problems found in the ring's page."},
	{MetricDeploysPerWk, "Deploys per week", "/wk", "higher", false, 5, "Successful deploys into production (DORA)."},
	{MetricLeadTimeHours, "Lead time", "h", "lower", false, 24, "Median hours from a version's first ring to production (DORA)."},
	{MetricChangeFailure, "Change failure rate", "%", "lower", false, 15, "Failed deploys and rollbacks as a share of all deploys (DORA)."},
	{MetricMTTRMinutes, "Time to restore", "min", "lower", false, 60, "Mean minutes from a failure to the next success (DORA)."},
}

// MissionMetricByID looks a metric up.
func MissionMetricByID(id string) (MissionMetric, bool) {
	for _, m := range MissionMetrics {
		if m.ID == id {
			return m, true
		}
	}
	return MissionMetric{}, false
}

// MissionConfig is one mission declared under an app's `missions:`.
type MissionConfig struct {
	// ID is a stable slug; default derived from Name. A config mission with
	// the id of a built-in one (security, speed, accessibility) replaces it.
	ID   string `yaml:"id" json:"id"`
	Name string `yaml:"name" json:"name"`
	// Objective is the goal in plain words, given to the crew.
	Objective string `yaml:"objective" json:"objective"`
	// Metric is a MissionMetrics id.
	Metric string `yaml:"metric" json:"metric"`
	// Ring is where a per-ring metric is measured. Default: the app's last
	// configured ring.
	Ring string `yaml:"ring" json:"ring,omitempty"`
	// Target is the value to reach: a maximum for "lower is better" metrics,
	// a minimum for "higher is better" ones.
	Target float64 `yaml:"target" json:"target"`
	// URL is the page the accessibility metric checks. Default: the ring's
	// first web link, else the origin of its health_url.
	URL string `yaml:"url" json:"url,omitempty"`
}

// MissionsConfig holds the global mission settings.
type MissionsConfig struct {
	// Defaults gives every app the built-in security, speed and accessibility
	// missions where they can be measured. Default true.
	Defaults *bool `yaml:"defaults"`
	// Interval is how often missions are measured. Default 5m.
	Interval Duration `yaml:"interval"`
	// AutoSuggest asks the crew for suggestions when a mission that was met
	// (or at risk) is missed. Default true. Suggestions can always be
	// requested by hand.
	AutoSuggest *bool `yaml:"auto_suggest"`
}

// DefaultsOn reports whether built-in missions apply.
func (m MissionsConfig) DefaultsOn() bool { return m.Defaults == nil || *m.Defaults }

// AutoSuggestOn reports whether a newly missed mission asks the crew.
func (m MissionsConfig) AutoSuggestOn() bool { return m.AutoSuggest == nil || *m.AutoSuggest }

// IntervalOr returns the measuring interval, default 5 minutes, minimum 30s.
func (m MissionsConfig) IntervalOr() time.Duration {
	if m.Interval <= 0 {
		return 5 * time.Minute
	}
	return max(m.Interval.Std(), 30*time.Second)
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// MissionSlug turns a name into an id.
func MissionSlug(name string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	return s
}

// LastRing returns the app's last configured ring ("" when none).
func (a AppConfig) LastRing() string {
	all := ring.All()
	for i := len(all) - 1; i >= 0; i-- {
		if _, ok := a.Rings[all[i].Name]; ok {
			return all[i].Name
		}
	}
	return ""
}

// Normalise fills defaults (id, ring) for app a.
func (m MissionConfig) Normalise(a AppConfig) MissionConfig {
	if m.ID == "" {
		m.ID = MissionSlug(m.Name)
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	if mm, ok := MissionMetricByID(m.Metric); ok && mm.PerRing && m.Ring == "" {
		m.Ring = a.LastRing()
	}
	if mm, ok := MissionMetricByID(m.Metric); ok && !mm.PerRing {
		m.Ring = ""
	}
	return m
}

// Validate checks one mission against app a.
func (m MissionConfig) Validate(a AppConfig) error {
	m = m.Normalise(a)
	where := fmt.Sprintf("application %q mission %q", a.Name, m.Name)
	if strings.TrimSpace(m.Name) == "" && m.ID == "" {
		return fmt.Errorf("application %q has a mission with no name", a.Name)
	}
	if m.ID == "" {
		return fmt.Errorf("%s: name must contain letters or digits", where)
	}
	if len(m.Name) > 80 || len(m.Objective) > 500 {
		return fmt.Errorf("%s: name (80) or objective (500 characters) is too long", where)
	}
	mm, ok := MissionMetricByID(m.Metric)
	if !ok {
		ids := make([]string, len(MissionMetrics))
		for i, x := range MissionMetrics {
			ids[i] = x.ID
		}
		return fmt.Errorf("%s: metric %q is unknown (want one of %s)", where, m.Metric, strings.Join(ids, ", "))
	}
	if mm.PerRing {
		if _, ok := a.Rings[m.Ring]; !ok {
			return fmt.Errorf("%s: ring %q is not configured for the app", where, m.Ring)
		}
	}
	if m.Target < 0 || (mm.Unit == "%" && m.Target > 100) {
		return fmt.Errorf("%s: target %g is out of range", where, m.Target)
	}
	if m.URL != "" {
		if m.Metric != MetricA11yIssues {
			return fmt.Errorf("%s: url only applies to the %s metric", where, MetricA11yIssues)
		}
		if u, err := url.Parse(m.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s: url %q is not an absolute http(s) URL", where, m.URL)
		}
	}
	return nil
}

func validateMissions(a AppConfig) error {
	seen := map[string]bool{}
	for _, m := range a.Missions {
		if err := m.Validate(a); err != nil {
			return err
		}
		id := m.Normalise(a).ID
		if seen[id] {
			return fmt.Errorf("application %q has two missions with id %q", a.Name, id)
		}
		seen[id] = true
	}
	return nil
}
