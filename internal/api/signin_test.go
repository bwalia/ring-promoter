package api

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/deployer"
	"github.com/example/ring-promoter/internal/health"
	"github.com/example/ring-promoter/internal/opsauth"
	"github.com/example/ring-promoter/internal/promoter"
	"github.com/example/ring-promoter/internal/store"
)

const rpOrigin = "https://rp.example.com"

// newSignInServer is a full server with "Login with OpsAPI" on, against a fake
// OpsAPI whose tokens are the keys below.
func newSignInServer(t *testing.T) http.Handler {
	t.Helper()
	me := map[string]string{
		"person":    `{"user":{"email":"Ops@Example.com","active":true}}`,
		"member":    `{"user":{"email":"dev@example.com"},"namespaces":[{"slug":"Platform","status":"active","member_status":"active"}]}`,
		"admin":     `{"user":{"email":"boss@example.com","roles":[{"role_name":"Administrative"}]}}`,
		"stranger":  `{"user":{"email":"who@example.com","active":true}}`,
		"suspended": `{"user":{"email":"dev@example.com"},"namespaces":[{"slug":"platform","member_status":"suspended"}]}`,
		"inactive":  `{"user":{"email":"ops@example.com","active":false}}`,
	}
	ops := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "broken" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		body, ok := me[token]
		if r.URL.Path != "/auth/me" || !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ops.Close)

	cfg := &config.Config{APIToken: "tok"}
	prom := promoter.New(cfg, store.NewMemory(), nil, deployer.NewLogDeployer(nil), health.AlwaysHealthy{}, nil)
	srv := NewServer(prom, "tok", "", http.NotFoundHandler(), time.Minute, nil, BuildInfo{}, nil)
	signIn, err := opsauth.New(config.OpsAPILoginConfig{
		URL: ops.URL, PublicURL: rpOrigin, SessionTTL: config.Duration(time.Hour),
		AllowedEmails: []string{"ops@example.com"}, AllowedNamespaces: []string{"platform"}, AllowedRoles: []string{"administrative"},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv.SetSignIn(signIn)
	return srv.Handler()
}

func serve(h http.Handler, method, target, body string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name && c.MaxAge >= 0 {
			return c
		}
	}
	return nil
}

// signIn runs /auth/start and then the callback OpsAPI would redirect to.
func signIn(t *testing.T, h http.Handler, startQuery, opsToken string) *httptest.ResponseRecorder {
	t.Helper()
	start := serve(h, "GET", "/auth/start?"+startQuery, "", nil)
	loc, err := url.Parse(start.Header().Get("Location"))
	if err != nil || start.Code != http.StatusFound || loc.Path != "/auth/signin" || loc.Query().Get("frontend_url") != rpOrigin {
		t.Fatalf("start: %d %q", start.Code, start.Header().Get("Location"))
	}
	state := cookieNamed(start, "rp_login_state")
	if state == nil || !state.HttpOnly || !state.Secure {
		t.Fatalf("state cookie: %+v", state)
	}
	return serve(h, "GET", "/auth/callback?token="+opsToken+"&redirect="+loc.Query().Get("from"), "", nil, state)
}

func TestConsoleSignIn(t *testing.T) {
	h := newSignInServer(t)
	rec := signIn(t, h, "next="+url.QueryEscape("/?app=web"), "person")
	session := cookieNamed(rec, "rp_session")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?app=web" || session == nil {
		t.Fatalf("callback: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie: %+v", session)
	}
	if rec = serve(h, "GET", "/auth/session", "", nil, session); !strings.Contains(rec.Body.String(), `"email":"ops@example.com"`) {
		t.Fatalf("session: %s", rec.Body)
	}
	if rec = serve(h, "GET", "/api/apps", "", nil, session); rec.Code != http.StatusOK {
		t.Fatalf("api with session: %d %s", rec.Code, rec.Body)
	}

	// Changes: from our own page, recorded under the signed-in email whatever
	// X-Actor claims; never from another origin, even a sibling subdomain.
	group := `{"name":"g","apps":[]}`
	rec = serve(h, "POST", "/api/groups", group, map[string]string{"Origin": "https://other.example.com", "Sec-Fetch-Site": "same-site"}, session)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin change: %d %s", rec.Code, rec.Body)
	}
	rec = serve(h, "POST", "/api/groups", group, map[string]string{"Origin": rpOrigin, "Sec-Fetch-Site": "same-origin", "X-Actor": "someone-else"}, session)
	if rec.Code >= 500 || rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
		t.Fatalf("own change: %d %s", rec.Code, rec.Body)
	}
	audit := serve(h, "GET", "/api/audit", "", nil, session).Body.String()
	if !strings.Contains(audit, "ops@example.com") || strings.Contains(audit, "someone-else") {
		t.Errorf("audit actor: %s", audit)
	}

	rec = serve(h, "GET", "/auth/logout", "", nil, session)
	if cookieNamed(rec, "rp_session") != nil || !strings.Contains(rec.Header().Get("Location"), "/auth/signout?frontend_url=") {
		t.Fatalf("logout: %q %v", rec.Header().Get("Location"), rec.Result().Cookies())
	}
}

func TestSignInAllowlist(t *testing.T) {
	h := newSignInServer(t)
	for _, token := range []string{"member", "admin"} {
		if rec := signIn(t, h, "", token); cookieNamed(rec, "rp_session") == nil {
			t.Errorf("%s refused: %q", token, rec.Header().Get("Location"))
		}
	}
	for token, reason := range map[string]string{
		"stranger": "denied", "suspended": "denied", "inactive": "rejected", "forged": "rejected", "broken": "unreachable",
	} {
		rec := signIn(t, h, "", token)
		if rec.Header().Get("Location") != "/?login_error="+reason || cookieNamed(rec, "rp_session") != nil {
			t.Errorf("%s: %q, want reason %s", token, rec.Header().Get("Location"), reason)
		}
	}
	// A callback that was not started in this browser.
	if rec := serve(h, "GET", "/auth/callback?token=person&redirect=x", "", nil); cookieNamed(rec, "rp_session") != nil {
		t.Error("callback without state accepted")
	}
	state := cookieNamed(serve(h, "GET", "/auth/start", "", nil), "rp_login_state")
	if rec := serve(h, "GET", "/auth/callback?token=person&redirect=wrong", "", nil, state); cookieNamed(rec, "rp_session") != nil {
		t.Error("callback with the wrong state accepted")
	}
}

func TestAppSignIn(t *testing.T) {
	h := newSignInServer(t)
	const verifier = "a-verifier-only-this-app-knows"
	sum := sha256.Sum256([]byte(verifier))
	start := "code_challenge=" + base64.RawURLEncoding.EncodeToString(sum[:])

	rec := signIn(t, h, start, "person")
	loc, _ := url.Parse(rec.Header().Get("Location"))
	code := loc.Query().Get("code")
	if loc.Scheme != "ringpromoter" || loc.Host != "auth" || code == "" || cookieNamed(rec, "rp_session") != nil {
		t.Fatalf("callback: %q", loc)
	}
	redeem := func(code, verifier string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"code": code, "code_verifier": verifier})
		return serve(h, "POST", "/auth/token", string(body), nil)
	}
	if rec := redeem(code, "stolen-code"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong verifier: %d", rec.Code)
	}
	var out struct{ Token, Email string }
	rec = redeem(code, verifier)
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Email != "ops@example.com" {
		t.Fatalf("redeem: %d %s", rec.Code, rec.Body)
	}
	bearer := func(v string) int {
		return serve(h, "GET", "/api/apps", "", map[string]string{"Authorization": "Bearer " + v}).Code
	}
	if got := bearer(out.Token); got != http.StatusOK {
		t.Errorf("session as bearer: %d", got)
	}
	if got := bearer(code); got != http.StatusUnauthorized {
		t.Errorf("code as bearer: %d", got)
	}
	if got := bearer("tok"); got != http.StatusOK {
		t.Errorf("API token: %d", got)
	}
	// Failures come back to the app, not to a web page.
	if rec := signIn(t, h, start, "stranger"); rec.Header().Get("Location") != "ringpromoter://auth?error=denied" {
		t.Errorf("denied: %q", rec.Header().Get("Location"))
	}
	if rec := serve(h, "GET", "/auth/start?code_challenge=short", "", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad challenge: %d", rec.Code)
	}
}

func TestSignInOff(t *testing.T) {
	h := newTestServer(t, "")
	if rec := serve(h, "GET", "/auth/session", "", nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"login_enabled":false`) {
		t.Fatalf("session: %d %s", rec.Code, rec.Body)
	}
	if rec := serve(h, "GET", "/auth/start", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("start: %d", rec.Code)
	}
	if rec := serve(h, "GET", "/api/apps", "", nil, &http.Cookie{Name: "rp_session", Value: "x.y"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("api: %d", rec.Code)
	}
}
