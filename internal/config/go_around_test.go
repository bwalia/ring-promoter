package config

import (
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func TestGoAroundFor_DefaultsOffAndAppOverridesGlobal(t *testing.T) {
	c := &Config{Apps: []AppConfig{{Name: "a"}, {Name: "b", GoAround: &GoAroundConfig{MaxAttempts: ptr(5), AI: ptr(false)}}}}
	if g := c.GoAroundFor("a"); g.Enabled() || !g.AI || !g.AutoFix || g.Backoff != 30*time.Second || g.MaxBackoff != 5*time.Minute {
		t.Fatalf("defaults = %+v, want off with AI and auto-fix on, 30s/5m", g)
	}
	c.GoAround = &GoAroundConfig{MaxAttempts: ptr(2), Backoff: ptr(Duration(10 * time.Second))}
	if g := c.GoAroundFor("a"); g.MaxAttempts != 2 || g.Backoff != 10*time.Second {
		t.Fatalf("global = %+v", g)
	}
	if g := c.GoAroundFor("b"); g.MaxAttempts != 5 || g.AI || g.Backoff != 10*time.Second {
		t.Fatalf("app override = %+v, want 5 attempts, AI off, global backoff", g)
	}
}

func TestGoAround_WaitDoublesAndCaps(t *testing.T) {
	g := GoAround{MaxAttempts: 4, Backoff: 30 * time.Second, MaxBackoff: 100 * time.Second}
	want := []time.Duration{30 * time.Second, 60 * time.Second, 100 * time.Second, 100 * time.Second}
	for i, w := range want {
		if got := g.Wait(i + 1); got != w {
			t.Errorf("Wait(%d) = %s, want %s", i+1, got, w)
		}
	}
	if got := g.Clamp(time.Hour); got != 100*time.Second {
		t.Errorf("Clamp(1h) = %s", got)
	}
	if got := g.Budget(time.Minute); got != 4*(time.Minute+100*time.Second) {
		t.Errorf("Budget = %s", got)
	}
}

func TestGoAround_Validate(t *testing.T) {
	for _, bad := range []*GoAroundConfig{
		{MaxAttempts: ptr(-1)}, {MaxAttempts: ptr(11)}, {Backoff: ptr(Duration(0))}, {MaxBackoff: ptr(Duration(-time.Second))},
	} {
		if err := bad.validate("x"); err == nil {
			t.Errorf("validate(%+v) = nil, want error", *bad)
		}
	}
	if err := (&GoAroundConfig{MaxAttempts: ptr(3)}).validate("x"); err != nil {
		t.Errorf("valid config: %v", err)
	}
}
