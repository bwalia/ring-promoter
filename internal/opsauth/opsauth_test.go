package opsauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
)

func newAuth(t *testing.T, mutate func(*config.OpsAPILoginConfig)) *Auth {
	t.Helper()
	cfg := config.OpsAPILoginConfig{
		URL: "https://ops.example.com", PublicURL: "https://rp.example.com",
		AllowedEmails: []string{"Ops@Example.com"}, AllowedNamespaces: []string{"platform"},
		SessionSecret: "k", SessionTTL: config.Duration(time.Hour),
	}
	if mutate != nil {
		mutate(&cfg)
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSession(t *testing.T) {
	a := newAuth(t, nil)
	now := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return now }
	s := a.newSession("ops@example.com", "email")

	if got := a.VerifySession(s); got != "ops@example.com" {
		t.Fatalf("valid session: %q", got)
	}
	for name, v := range map[string]string{
		"tampered":              "x" + s,
		"empty":                 "",
		"email not allowed":     a.newSession("other@example.com", "email"),
		"group not allowed":     a.newSession("ops@example.com", "namespace:gone"),
		"unknown grant":         a.newSession("ops@example.com", "bogus"),
		"a code, not a session": a.seal(claims{Kind: kindCode, Email: "ops@example.com", Grant: "email"}, time.Hour),
	} {
		if got := a.VerifySession(v); got != "" {
			t.Errorf("%s: accepted as %q", name, got)
		}
	}

	// Same key, group dropped from the config: its members are signed out.
	member := a.newSession("dev@example.com", "namespace:platform")
	if a.VerifySession(member) == "" {
		t.Fatal("group session refused")
	}
	b := newAuth(t, func(c *config.OpsAPILoginConfig) { c.AllowedNamespaces = nil })
	b.now = a.now
	if b.VerifySession(member) != "" {
		t.Error("session survived its group being removed")
	}

	now = now.Add(2 * time.Hour)
	if a.VerifySession(s) != "" {
		t.Error("expired session accepted")
	}
	if (*Auth)(nil).VerifySession(s) != "" {
		t.Error("nil Auth accepted a session")
	}
}

func TestNewNeedsAllowlist(t *testing.T) {
	if _, err := New(config.OpsAPILoginConfig{URL: "https://o", PublicURL: "https://p", AllowedEmails: []string{" "}}); err == nil {
		t.Fatal("a login open to every OpsAPI account must be refused")
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/?app=web&tab=gates": "/?app=web&tab=gates", "": "/", "https://evil.example": "/", "//evil.example": "/",
		`/\evil.example`: "/", "/\t/evil.example": "/", "/auth/logout": "/",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckOrigin(t *testing.T) {
	a := newAuth(t, nil)
	req := func(method, origin, site string) *http.Request {
		// The edge proxy may rewrite Host, so it deliberately differs here.
		r := httptest.NewRequest(method, "http://10.0.0.1/api/x", nil)
		r.Header.Set("Origin", origin)
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		return r
	}
	for _, ok := range []*http.Request{req("POST", "https://rp.example.com", "same-origin"), req("POST", "https://rp.example.com", ""), req("GET", "https://x.example.com", "same-site")} {
		if err := a.CheckOrigin(ok); err != nil {
			t.Errorf("%s from %s refused: %v", ok.Method, ok.Header.Get("Origin"), err)
		}
	}
	for _, bad := range []*http.Request{req("POST", "https://sibling.example.com", "same-site"), req("DELETE", "https://evil.example", "cross-site"), req("POST", "https://evil.example", "")} {
		if a.CheckOrigin(bad) == nil {
			t.Errorf("%s from %s accepted", bad.Method, bad.Header.Get("Origin"))
		}
	}
}
