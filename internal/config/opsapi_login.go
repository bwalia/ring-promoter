package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

const defaultSessionTTL = 12 * time.Hour

// OpsAPILoginConfig turns on "Login with OpsAPI" for the web console and the
// iOS/macOS app (see internal/opsauth). The API token keeps working beside it,
// for CI and other API clients.
type OpsAPILoginConfig struct {
	// URL is OpsAPI's base URL, e.g. "https://opsapi.workstation.co.uk".
	URL string `yaml:"url"`
	// PublicURL is this server's origin as browsers see it, e.g.
	// "https://rp.workstation.co.uk". OpsAPI must trust it (its CORS domains or
	// PASSWORD_RESET_ALLOWED_ORIGINS): it only hands a sign-in back to it.
	PublicURL string `yaml:"public_url"`
	// Who may sign in; matching any one entry is enough. Without any entry the
	// login stays off, because OpsAPI accounts can be self-registered.
	AllowedEmails     []string `yaml:"allowed_emails"`     // specific people
	AllowedNamespaces []string `yaml:"allowed_namespaces"` // active members of these OpsAPI namespaces (slugs)
	AllowedRoles      []string `yaml:"allowed_roles"`      // holders of these OpsAPI global roles
	// SessionSecret signs sessions. Prefer RP_SESSION_SECRET over the file.
	// Empty = a random key per process, so a restart signs everyone out.
	SessionSecret string `yaml:"session_secret"`
	// SessionTTL is how long a sign-in lasts. Default 12h.
	SessionTTL Duration `yaml:"session_ttl"`
}

// HasAllowlist reports whether anybody at all may sign in.
func (o OpsAPILoginConfig) HasAllowlist() bool {
	for _, list := range [][]string{o.AllowedEmails, o.AllowedNamespaces, o.AllowedRoles} {
		for _, v := range list {
			if strings.TrimSpace(v) != "" {
				return true
			}
		}
	}
	return false
}

// Enabled reports whether OpsAPI login is fully configured.
func (o OpsAPILoginConfig) Enabled() bool { return o.URL != "" && o.HasAllowlist() }

func (o *OpsAPILoginConfig) applyEnv() {
	for name, dst := range map[string]*string{
		"RP_OPSAPI_URL":     &o.URL,
		"RP_PUBLIC_URL":     &o.PublicURL,
		"RP_SESSION_SECRET": &o.SessionSecret,
	} {
		if v := os.Getenv(name); v != "" {
			*dst = v
		}
	}
	for name, dst := range map[string]*[]string{
		"RP_OPSAPI_ALLOWED_EMAILS":     &o.AllowedEmails,
		"RP_OPSAPI_ALLOWED_NAMESPACES": &o.AllowedNamespaces,
		"RP_OPSAPI_ALLOWED_ROLES":      &o.AllowedRoles,
	} {
		if v := os.Getenv(name); v != "" {
			*dst = strings.Split(v, ",")
		}
	}
	if v := os.Getenv("RP_SESSION_TTL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			o.SessionTTL = Duration(d)
		}
	}
}

func (o *OpsAPILoginConfig) applyDefaults() {
	o.URL = strings.TrimRight(strings.TrimSpace(o.URL), "/")
	o.PublicURL = strings.TrimRight(strings.TrimSpace(o.PublicURL), "/")
	if o.SessionTTL == 0 {
		o.SessionTTL = Duration(defaultSessionTTL)
	}
}

func (o OpsAPILoginConfig) validate() error {
	if o.URL == "" {
		return nil
	}
	if u, err := url.Parse(o.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("opsapi_login.url %q must be an absolute http(s) URL", o.URL)
	}
	u, err := url.Parse(o.PublicURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || o.PublicURL != u.Scheme+"://"+u.Host {
		return fmt.Errorf("opsapi_login.public_url %q must be this server's origin, such as https://rp.example.com", o.PublicURL)
	}
	if o.SessionTTL.Std() <= 0 {
		return fmt.Errorf("opsapi_login.session_ttl must be positive")
	}
	return nil
}
