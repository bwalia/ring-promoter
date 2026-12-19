package config

import (
	"fmt"
	"time"
)

// Go-around: when a seed or promotion fails to deploy (or deploys but never
// gets healthy), Ring Promoter waits and tries again, up to MaxAttempts more
// times, like an aircraft that aborts a landing and comes round again. Only
// deploy, health and timeout failures go around; a closed gate, a security
// block or an AI no-go never does. Between attempts the built-in rules (and
// the AI crew, when enabled) pick a safe remedy: retry, wait longer, give the
// health check more patience, or stop.
//
// Set globally under `go_around:` and override per app under
// `apps[].go_around:`. Off unless max_attempts is above 0.

const (
	defaultGoAroundBackoff    = 30 * time.Second
	defaultGoAroundMaxBackoff = 5 * time.Minute
	// maxGoAroundAttempts caps configured attempts so a typo cannot loop for a day.
	maxGoAroundAttempts = 10
)

// GoAroundConfig is one go-around policy. Pointer fields distinguish "unset"
// (inherit the global value or the default) from an explicit zero / false.
type GoAroundConfig struct {
	// MaxAttempts is how many more tries follow the first failed one.
	// 0 (or unset everywhere) turns go-around off.
	MaxAttempts *int `yaml:"max_attempts"`
	// Backoff is the wait before the first go-around; each later one doubles
	// it, up to MaxBackoff. Default 30s.
	Backoff *Duration `yaml:"backoff"`
	// MaxBackoff caps any single wait, including one the AI asks for. Default 5m.
	MaxBackoff *Duration `yaml:"max_backoff"`
	// AI lets the AI crew choose the remedy between attempts, using the app's
	// learned blockers. Needs an AI crew. Default true.
	AI *bool `yaml:"ai"`
	// AutoFix asks the fixer agent for a permanent fix once every attempt has
	// failed. Needs an AI crew. Default true.
	AutoFix *bool `yaml:"auto_fix"`
}

// GoAround is a resolved go-around policy.
type GoAround struct {
	MaxAttempts int           `json:"max_attempts"`
	Backoff     time.Duration `json:"-"`
	MaxBackoff  time.Duration `json:"-"`
	AI          bool          `json:"ai"`
	AutoFix     bool          `json:"auto_fix"`
	// BackoffSeconds and MaxBackoffSeconds mirror the durations for JSON.
	BackoffSeconds    int `json:"backoff_seconds"`
	MaxBackoffSeconds int `json:"max_backoff_seconds"`
}

// Enabled reports whether failed deploys go around at all.
func (g GoAround) Enabled() bool { return g.MaxAttempts > 0 }

// Wait returns the backoff before go-around n (1-based): Backoff doubled for
// each earlier go-around, capped at MaxBackoff.
func (g GoAround) Wait(n int) time.Duration {
	w := g.Backoff
	for i := 1; i < n && w < g.MaxBackoff; i++ {
		w *= 2
	}
	return min(w, g.MaxBackoff)
}

// Clamp caps a wait (e.g. one the AI proposed) at MaxBackoff.
func (g GoAround) Clamp(d time.Duration) time.Duration {
	return max(min(d, g.MaxBackoff), 0)
}

// Budget is the most time a go-around operation can take beyond its first
// attempt: one extra operation timeout per attempt plus every wait. Callers add
// it to the operation's own deadline so go-arounds are not cut short.
func (g GoAround) Budget(perAttempt time.Duration) time.Duration {
	var total time.Duration
	for n := 1; n <= g.MaxAttempts; n++ {
		total += perAttempt + g.MaxBackoff
	}
	return total
}

func (c *GoAroundConfig) validate(where string) error {
	if c == nil {
		return nil
	}
	if c.MaxAttempts != nil && (*c.MaxAttempts < 0 || *c.MaxAttempts > maxGoAroundAttempts) {
		return fmt.Errorf("%s go_around.max_attempts must be between 0 and %d", where, maxGoAroundAttempts)
	}
	if c.Backoff != nil && c.Backoff.Std() <= 0 {
		return fmt.Errorf("%s go_around.backoff must be positive", where)
	}
	if c.MaxBackoff != nil && c.MaxBackoff.Std() <= 0 {
		return fmt.Errorf("%s go_around.max_backoff must be positive", where)
	}
	return nil
}

// GoAroundFor resolves the go-around policy for one app: the app's settings
// over the global ones over the defaults.
func (c *Config) GoAroundFor(app string) GoAround {
	g := GoAround{Backoff: defaultGoAroundBackoff, MaxBackoff: defaultGoAroundMaxBackoff, AI: true, AutoFix: true}
	layers := []*GoAroundConfig{c.GoAround}
	if ac, ok := c.App(app); ok {
		layers = append(layers, ac.GoAround)
	}
	for _, l := range layers {
		if l == nil {
			continue
		}
		if l.MaxAttempts != nil {
			g.MaxAttempts = *l.MaxAttempts
		}
		if l.Backoff != nil {
			g.Backoff = l.Backoff.Std()
		}
		if l.MaxBackoff != nil {
			g.MaxBackoff = l.MaxBackoff.Std()
		}
		if l.AI != nil {
			g.AI = *l.AI
		}
		if l.AutoFix != nil {
			g.AutoFix = *l.AutoFix
		}
	}
	g.MaxAttempts = min(max(g.MaxAttempts, 0), maxGoAroundAttempts)
	if g.Backoff > g.MaxBackoff {
		g.Backoff = g.MaxBackoff
	}
	g.BackoffSeconds = int(g.Backoff / time.Second)
	g.MaxBackoffSeconds = int(g.MaxBackoff / time.Second)
	return g
}
