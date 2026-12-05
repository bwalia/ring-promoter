package main

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/example/ring-promoter/internal/config"
)

// With no Claude key or Ollama secret, the first configured provider stands in
// as the default, so the built-in crew still comes aboard.
func TestBuildCrewFallsBackToFirstProvider(t *testing.T) {
	cfg := &config.Config{AI: config.AIConfig{Providers: []config.AIProviderConfig{
		{Name: "ollama-workstation", Kind: config.AIKindOpenAI, URL: "http://127.0.0.1:1/v1", Model: "m"},
	}}}
	crew := buildCrew(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(crew) != len(builtinCrew) {
		t.Fatalf("want the built-in crew of %d, got %d", len(builtinCrew), len(crew))
	}
	for _, a := range crew {
		if !strings.Contains(a.ProviderName, "ollama-workstation") {
			t.Errorf("%s runs on %q, want ollama-workstation", a.Name, a.ProviderName)
		}
	}
	if got := buildCrew(&config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil))); len(got) != 0 {
		t.Errorf("no providers should mean no crew, got %d", len(got))
	}
}
