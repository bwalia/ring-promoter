// Package opsauth is "Login with OpsAPI" for the web console and the native
// app. OpsAPI is the identity provider. A browser is sent to
//
//	<OpsAPI>/auth/signin?frontend_url=<PublicURL>&from=<state>
//
// which signs the person in and comes back to
//
//	<PublicURL>/auth/callback?token=<OpsAPI JWT>&redirect=<state>
//
// The callback checks the state against the cookie it set, asks OpsAPI whose
// token it is (GET /auth/me, so OpsAPI's signing key is never needed here),
// checks the allowlist, and issues Ring Promoter's own HMAC-signed session. The
// OpsAPI token is not kept.
//
// The console gets the session as an HttpOnly cookie. The app runs the same
// flow in the system sign-in sheet, whose cookies it cannot read, so it gets a
// one-minute code on its URL scheme and swaps it for the session at POST
// /auth/token. PKCE ties the code to the app instance that asked.
//
// A session records the allowlist entry that let the person in, and is refused
// once that entry leaves the config. Being removed from a namespace or role in
// OpsAPI takes effect at the next sign-in (at most the session TTL later).
package opsauth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/config"
)

const (
	sessionCookie = "rp_session"
	stateCookie   = "rp_login_state"
	stateTTL      = 10 * time.Minute
	codeTTL       = time.Minute
	// appCallback is the native app's URL scheme. Fixed, so a sign-in can never
	// be redirected anywhere the caller chooses.
	appCallback = "ringpromoter://auth"
)

// Why a sign-in failed, as passed to the console (?login_error=) and the app
// (?error=), which hold the wording.
const (
	failExpired     = "expired"
	failRejected    = "rejected"
	failUnreachable = "unreachable"
	failDenied      = "denied"
)

// Auth runs the login. A nil *Auth is valid and means the login is off.
type Auth struct {
	base       string // OpsAPI, no trailing slash
	public     string // our origin, no trailing slash
	emails     map[string]bool
	namespaces map[string]bool
	roles      map[string]bool
	key        []byte
	ttl        time.Duration
	client     *http.Client
	now        func() time.Time
	origin     *http.CrossOriginProtection
}

// New builds the login from a validated, enabled config.
func New(cfg config.OpsAPILoginConfig) (*Auth, error) {
	if !cfg.HasAllowlist() {
		return nil, errors.New("opsapi login: set allowed emails, namespaces or roles; any OpsAPI account could sign in otherwise")
	}
	key := []byte(strings.TrimSpace(cfg.SessionSecret))
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	}
	origin := http.NewCrossOriginProtection()
	if err := origin.AddTrustedOrigin(cfg.PublicURL); err != nil {
		return nil, fmt.Errorf("opsapi login: public URL: %w", err)
	}
	return &Auth{
		base:       cfg.URL,
		public:     cfg.PublicURL,
		emails:     set(cfg.AllowedEmails),
		namespaces: set(cfg.AllowedNamespaces),
		roles:      set(cfg.AllowedRoles),
		key:        key,
		ttl:        cfg.SessionTTL.Std(),
		client:     &http.Client{Timeout: 10 * time.Second},
		now:        time.Now,
		origin:     origin,
	}, nil
}

func normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func set(in []string) map[string]bool {
	out := map[string]bool{}
	for _, v := range in {
		if v = normalize(v); v != "" {
			out[v] = true
		}
	}
	return out
}

// ---- signed values: base64(JSON) "." base64(HMAC-SHA256) ----

// claims is the content of every signed value. Kind keeps one sort from being
// passed off as another.
type claims struct {
	Kind    string `json:"k"`
	Expires int64  `json:"x"`
	// Session and code.
	Email string `json:"e,omitempty"`
	Grant string `json:"g,omitempty"` // "email", "namespace:<slug>" or "role:<name>"
	// State.
	State string `json:"s,omitempty"`
	Next  string `json:"n,omitempty"`
	// State and code of an app sign-in: the PKCE S256 challenge.
	Challenge string `json:"c,omitempty"`
}

const (
	kindSession = "session"
	kindState   = "state"
	kindCode    = "code"
)

func (a *Auth) mac(payload string) string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *Auth) seal(c claims, ttl time.Duration) string {
	c.Expires = a.now().Add(ttl).Unix()
	raw, _ := json.Marshal(c) // strings and an int: cannot fail
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + a.mac(payload)
}

func (a *Auth) open(kind, value string) (claims, bool) {
	payload, mac, ok := strings.Cut(value, ".")
	if !ok || !hmac.Equal([]byte(mac), []byte(a.mac(payload))) {
		return claims{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return claims{}, false
	}
	var c claims
	if json.Unmarshal(raw, &c) != nil || c.Kind != kind || a.now().Unix() >= c.Expires {
		return claims{}, false
	}
	return c, true
}

// VerifySession returns the signed-in email for a session value, or "".
func (a *Auth) VerifySession(value string) string {
	if a == nil {
		return ""
	}
	c, ok := a.open(kindSession, value)
	if !ok || !a.stillAllowed(c.Email, c.Grant) {
		return ""
	}
	return c.Email
}

// CookieSession returns the email of the request's session cookie, or "".
func (a *Auth) CookieSession(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return a.VerifySession(c.Value)
}

// CheckOrigin refuses a state-changing browser request sent by another origin.
// SameSite alone is not enough: sibling subdomains count as the same site.
func (a *Auth) CheckOrigin(r *http.Request) error { return a.origin.Check(r) }

// ---- allowlist ----

// grantFor returns the allowlist entry that admits this identity, or "".
// Specific people first, so their session survives a group being removed.
func (a *Auth) grantFor(id identity) string {
	if a.emails[id.email] {
		return "email"
	}
	for _, ns := range id.namespaces {
		if a.namespaces[ns] {
			return "namespace:" + ns
		}
	}
	for _, role := range id.roles {
		if a.roles[role] {
			return "role:" + role
		}
	}
	return ""
}

func (a *Auth) stillAllowed(email, grant string) bool {
	switch kind, value, _ := strings.Cut(grant, ":"); kind {
	case "email":
		return a.emails[email]
	case "namespace":
		return a.namespaces[value]
	case "role":
		return a.roles[value]
	}
	return false
}

// ---- routes ----

func (a *Auth) setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	c := &http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true,
		Secure: strings.HasPrefix(a.public, "https://"),
		// Lax, not Strict: the callback arrives by a redirect from OpsAPI.
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl.Seconds()),
	}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// private keeps sign-in responses out of caches and their URLs, which can hold
// a token, out of Referer headers.
func private(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HandleSession tells a client whether to offer the login, and whether its
// cookie is already signed in. Works on a nil Auth.
func (a *Auth) HandleSession(w http.ResponseWriter, r *http.Request) {
	private(w)
	email := a.CookieSession(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"login_enabled": a != nil, "authenticated": email != "", "email": email,
	})
}

// HandleStart sends the browser to OpsAPI with a fresh state bound to a cookie.
// The app passes code_challenge (PKCE S256); the console passes next.
func (a *Auth) HandleStart(w http.ResponseWriter, r *http.Request) {
	private(w)
	q := r.URL.Query()
	challenge := q.Get("code_challenge")
	if q.Has("code_challenge") {
		if raw, err := base64.RawURLEncoding.DecodeString(challenge); err != nil || len(raw) != sha256.Size {
			http.Error(w, "code_challenge must be a base64url SHA-256", http.StatusBadRequest)
			return
		}
	}
	state := rand.Text() // OpsAPI's "from" allows [A-Za-z0-9-._~/] only
	a.setCookie(w, stateCookie, a.seal(claims{
		Kind: kindState, State: state, Next: safeNext(q.Get("next")), Challenge: challenge,
	}, stateTTL), stateTTL)

	to := url.Values{"frontend_url": {a.public}, "from": {state}}
	if q.Get("prompt") == "login" { // offer a different account
		to.Set("prompt", "login")
	}
	http.Redirect(w, r, a.base+"/auth/signin?"+to.Encode(), http.StatusFound)
}

// HandleCallback finishes a sign-in that HandleStart began.
func (a *Auth) HandleCallback(w http.ResponseWriter, r *http.Request) {
	private(w)
	q := r.URL.Query()
	var st claims
	ok := false
	if c, err := r.Cookie(stateCookie); err == nil {
		st, ok = a.open(kindState, c.Value)
	}
	a.setCookie(w, stateCookie, "", 0) // single use

	fail := func(reason string) {
		to := "/?login_error=" + reason
		if st.Challenge != "" {
			to = appCallback + "?error=" + reason
		}
		http.Redirect(w, r, to, http.StatusFound)
	}
	token := strings.TrimSpace(q.Get("token"))
	if !ok || token == "" || !hmac.Equal([]byte(st.State), []byte(q.Get("redirect"))) {
		fail(failExpired)
		return
	}
	id, err := a.whoAmI(r.Context(), token)
	if errors.Is(err, errNotAuthenticated) {
		fail(failRejected)
		return
	}
	if err != nil {
		fail(failUnreachable)
		return
	}
	grant := a.grantFor(id)
	if grant == "" {
		fail(failDenied)
		return
	}
	if st.Challenge != "" {
		code := a.seal(claims{Kind: kindCode, Email: id.email, Grant: grant, Challenge: st.Challenge}, codeTTL)
		http.Redirect(w, r, appCallback+"?code="+url.QueryEscape(code), http.StatusFound)
		return
	}
	a.setCookie(w, sessionCookie, a.newSession(id.email, grant), a.ttl)
	http.Redirect(w, r, st.Next, http.StatusFound)
}

func (a *Auth) newSession(email, grant string) string {
	return a.seal(claims{Kind: kindSession, Email: email, Grant: grant}, a.ttl)
}

// HandleToken swaps the app's code for a session, which it then sends as an
// ordinary bearer token.
func (a *Auth) HandleToken(w http.ResponseWriter, r *http.Request) {
	private(w)
	var in struct {
		Code     string `json:"code"`
		Verifier string `json:"code_verifier"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	c, ok := a.open(kindCode, in.Code)
	sum := sha256.Sum256([]byte(in.Verifier))
	if !ok || !hmac.Equal([]byte(c.Challenge), []byte(base64.RawURLEncoding.EncodeToString(sum[:]))) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "this sign-in has expired; sign in again"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": a.newSession(c.Email, c.Grant), "email": c.Email})
}

// HandleLogout ends the console's session, and OpsAPI's with it.
func (a *Auth) HandleLogout(w http.ResponseWriter, r *http.Request) {
	private(w)
	a.setCookie(w, sessionCookie, "", 0)
	http.Redirect(w, r, a.base+"/auth/signout?frontend_url="+url.QueryEscape(a.public), http.StatusFound)
}

// safeNext keeps the redirect after a sign-in on this site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.HasPrefix(next, `/\`) || strings.HasPrefix(next, "/auth/") {
		return "/"
	}
	if u, err := url.Parse(next); err != nil || u.Scheme != "" || u.Host != "" {
		return "/"
	}
	return next
}

// ---- OpsAPI ----

type identity struct {
	email      string
	namespaces []string
	roles      []string
}

var errNotAuthenticated = errors.New("opsapi did not accept the token")

// whoAmI asks OpsAPI whose token this is.
func (a *Auth) whoAmI(ctx context.Context, token string) (identity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+"/auth/me", nil)
	if err != nil {
		return identity{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return identity{}, fmt.Errorf("calling OpsAPI: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return identity{}, errNotAuthenticated
	default:
		return identity{}, fmt.Errorf("OpsAPI /auth/me returned HTTP %d", resp.StatusCode)
	}

	var me struct {
		User struct {
			Email  string `json:"email"`
			Active *bool  `json:"active"`
			Roles  []struct {
				RoleName string `json:"role_name"`
				Name     string `json:"name"`
			} `json:"roles"`
		} `json:"user"`
		// OpsAPI lists only active memberships of active namespaces; the
		// statuses are checked again here in case that ever changes.
		Namespaces []struct {
			Slug         string `json:"slug"`
			Status       string `json:"status"`
			MemberStatus string `json:"member_status"`
		} `json:"namespaces"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&me); err != nil {
		return identity{}, fmt.Errorf("reading OpsAPI /auth/me: %w", err)
	}
	if me.User.Active != nil && !*me.User.Active {
		return identity{}, errNotAuthenticated
	}
	id := identity{email: normalize(me.User.Email)}
	if id.email == "" {
		return identity{}, errors.New("OpsAPI /auth/me returned no email")
	}
	active := func(s string) bool { return s == "" || strings.EqualFold(s, "active") }
	for _, ns := range me.Namespaces {
		if active(ns.Status) && active(ns.MemberStatus) {
			id.namespaces = append(id.namespaces, normalize(ns.Slug))
		}
	}
	for _, role := range me.User.Roles {
		name := role.RoleName
		if name == "" {
			name = role.Name
		}
		id.roles = append(id.roles, normalize(name))
	}
	return id, nil
}
