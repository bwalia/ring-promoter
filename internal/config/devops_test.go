package config

import (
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
