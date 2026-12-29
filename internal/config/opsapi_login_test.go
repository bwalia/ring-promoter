package config

import "testing"

func TestOpsAPILogin(t *testing.T) {
	load := func() (OpsAPILoginConfig, error) {
		var o OpsAPILoginConfig
		o.applyEnv()
		o.applyDefaults()
		return o, o.validate()
	}
	t.Setenv("RP_OPSAPI_URL", "https://ops.example.com/")
	t.Setenv("RP_PUBLIC_URL", "https://rp.example.com/")

	// Without anybody allowed it loads, but stays off.
	if o, err := load(); err != nil || o.Enabled() {
		t.Errorf("empty allowlist: enabled=%v err=%v", o.Enabled(), err)
	}

	t.Setenv("RP_OPSAPI_ALLOWED_EMAILS", "a@example.com, b@example.com")
	o, err := load()
	if err != nil || !o.Enabled() || len(o.AllowedEmails) != 2 || o.URL != "https://ops.example.com" || o.SessionTTL.Std() != defaultSessionTTL {
		t.Errorf("got %+v, %v", o, err)
	}

	for _, bad := range []string{"", "rp.example.com", "https://rp.example.com/console"} {
		if err := (OpsAPILoginConfig{URL: "https://ops", PublicURL: bad, SessionTTL: 1}).validate(); err == nil {
			t.Errorf("public URL %q accepted", bad)
		}
	}
}
