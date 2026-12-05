package promoter

import (
	"strings"
	"testing"
)

func TestRedactPrompt(t *testing.T) {
	// Fixtures are assembled at runtime so secret scanners do not flag the
	// test file itself; they are fake values in real token shapes.
	ghToken := "gh" + "p_" + strings.Repeat("Ab1", 12)
	anthropicKey := "sk-" + "ant-api03-" + strings.Repeat("x7", 12)
	jwt := "ey" + "JhbGciOiJIUzI1NiJ9." + "eyJzdWIiOiIxIn0." + strings.Repeat("Q", 32)
	in := `deploy failed: Get "https://user:hunter2@api.example.com/health" from 10.0.0.12:8080
token=abc123 key ` + ghToken + ` ` + anthropicKey + `
jwt ` + jwt + `
mail ops@example.com host db.prod.internal`
	full := redactPrompt(in, true)
	for _, leak := range []string{"hunter2", "abc123", "ghp_", "sk-ant", "eyJhbGci"} {
		if strings.Contains(full, leak) {
			t.Errorf("full share leaked secret %q: %s", leak, full)
		}
	}
	if !strings.Contains(full, "api.example.com") || !strings.Contains(full, "ops@example.com") {
		t.Errorf("full share should keep hosts and emails: %s", full)
	}
	red := redactPrompt(in, false)
	for _, leak := range []string{"example.com", "10.0.0.12", "ops@", "db.prod.internal", "hunter2"} {
		if strings.Contains(red, leak) {
			t.Errorf("redacted share leaked %q: %s", leak, red)
		}
	}
	if !strings.Contains(red, "deploy failed") {
		t.Errorf("redaction removed the meaning: %s", red)
	}
}
