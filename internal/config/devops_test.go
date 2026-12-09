package config

import (
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestDurationAcceptsDays(t *testing.T) {
	var s struct {
		W Duration `yaml:"w"`
	}
	for in, want := range map[string]time.Duration{"30d": 720 * time.Hour, "0d": 0, "36h": 36 * time.Hour} {
		if err := yaml.Unmarshal([]byte("w: "+in), &s); err != nil || s.W.Std() != want {
			t.Errorf("%s: got %v, %v; want %v", in, s.W.Std(), err, want)
		}
	}
	if err := yaml.Unmarshal([]byte("w: xd"), &s); err == nil {
		t.Error("xd should not parse")
	}
}

func TestSecretScanningValidation(t *testing.T) {
	t.Setenv("RP_API_TOKEN", "tok")
	if _, err := Load(writeConfig(t, "secret_scanning: { scanner: bitbucket }\n"+baseApps)); err == nil || !strings.Contains(err.Error(), "builtin, github, gitlab") {
		t.Fatalf("unknown scanner: want a helpful error, got %v", err)
	}
	cfg, err := Load(writeConfig(t, "secret_scanning: { scanner: gitlab, gitlab_job: secrets }\n"+baseApps))
	if err != nil || cfg.SecretScanning.ScannerOr() != SecretScannerGitLab || !cfg.SecretScanning.ScansOnSeed() {
		t.Fatalf("gitlab: %+v %v", cfg.SecretScanning, err)
	}
}

// rollout_timeout is per app, and must leave room inside operation_timeout.
func TestRolloutTimeout(t *testing.T) {
	t.Setenv("RP_API_TOKEN", "tok")
	app := func(rt string) string {
		return "operation_timeout: 10m\n" + strings.Replace(baseApps, "    rings:", "    rollout_timeout: "+rt+"\n    rings:", 1)
	}
	cfg, err := Load(writeConfig(t, app("5m")))
	if err != nil || cfg.Apps[0].RolloutTimeout.Std() != 5*time.Minute {
		t.Fatalf("5m: %+v %v", cfg.Apps[0].RolloutTimeout, err)
	}
	if _, err := Load(writeConfig(t, app("10m"))); err == nil || !strings.Contains(err.Error(), "shorter than operation_timeout") {
		t.Fatalf("10m must not fit a 10m operation_timeout: %v", err)
	}
	cfg, err = Load(writeConfig(t, baseApps))
	if err != nil || cfg.Apps[0].RolloutTimeout != 0 {
		t.Fatalf("unset: %+v %v", cfg.Apps[0].RolloutTimeout, err)
	}
}
