package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/llm"
	"github.com/example/ring-promoter/internal/llm/claude"
	"github.com/example/ring-promoter/internal/llm/ollama"
	"github.com/example/ring-promoter/internal/llm/openai"
	"github.com/example/ring-promoter/internal/promoter"
)

// builtinCrew staffs every checkpoint when config declares no agents but an
// AI provider is available: a release captain for every level, specialists
// for security and reliability, and the code fixer.
var builtinCrew = []config.AIAgentConfig{
	{Name: "release-captain", Role: "Release captain — overall go / no-go", Levels: nil},
	{Name: "appsec-sentinel", Role: "AppSec reviewer — secrets, dependencies, images, IaC", Levels: []string{"git", "docker", "terraform"}},
	{Name: "sre-watch", Role: "SRE — runtime health, metrics, error budget", Levels: []string{"kubernetes", "metrics", "error-budget"}},
	{Name: "code-fixer", Role: "AI code fixer — permanent fixes for recurring blockers", Fixer: true, Levels: []string{}},
}

type providerInfo struct {
	p     llm.Provider
	model string
	full  bool
}

// buildCrew resolves config providers and agents into crew members. A
// provider whose key is missing is skipped with a warning, and so are the
// agents using it, so one missing key never takes the whole crew down.
func buildCrew(cfg *config.Config, logger *slog.Logger) []promoter.AIAgent {
	providers := map[string]providerInfo{}
	switch {
	case cfg.Claude.Enabled():
		model := cfg.Claude.Model
		providers["default"] = providerInfo{claude.New(cfg.Claude.APIKey, model, logger), model, true}
	case cfg.Ollama.Enabled():
		providers["default"] = providerInfo{ollama.New(cfg.Ollama.URL, cfg.Ollama.Model, cfg.Ollama.JWTSecret, logger), cfg.Ollama.Model, true}
	}
	for _, pc := range cfg.AI.Providers {
		key := ""
		if pc.APIKeyEnv != "" {
			key = os.Getenv(pc.APIKeyEnv)
		}
		switch pc.Kind {
		case config.AIKindClaude:
			if key == "" {
				logger.Warn("ai provider skipped: no api key", "provider", pc.Name, "env", pc.APIKeyEnv)
				continue
			}
			providers[pc.Name] = providerInfo{claude.New(key, pc.Model, logger), pc.Model, pc.SharesFull()}
		case config.AIKindOllama:
			providers[pc.Name] = providerInfo{ollama.New(pc.URL, pc.Model, key, logger), pc.Model, pc.SharesFull()}
		case config.AIKindOpenAI:
			providers[pc.Name] = providerInfo{openai.New(pc.Name, pc.URL, pc.Model, key), pc.Model, pc.SharesFull()}
		}
	}
	// No Claude key or Ollama secret: the first configured provider stands in
	// as the default, so a crew can run on (say) a self-hosted OpenAI-compatible
	// endpoint alone, and Claude takes over as soon as its key is set.
	if _, ok := providers["default"]; !ok {
		for _, pc := range cfg.AI.Providers {
			if info, ok := providers[pc.Name]; ok {
				providers["default"] = info
				break
			}
		}
	}
	agents := cfg.AI.Agents
	if len(agents) == 0 {
		if _, ok := providers["default"]; !ok {
			return nil
		}
		agents = builtinCrew
	}
	var crew []promoter.AIAgent
	for _, a := range agents {
		name := a.Provider
		if name == "" {
			name = "default"
		}
		pi, ok := providers[name]
		if !ok {
			logger.Warn("ai agent skipped: provider unavailable", "agent", a.Name, "provider", name)
			continue
		}
		crew = append(crew, promoter.AIAgent{
			Name: a.Name, Role: a.Role, ProviderName: fmt.Sprintf("%s (%s)", name, pi.p.Name()), Model: pi.model,
			Levels: a.Levels, Instructions: a.Instructions, Fixer: a.Fixer, Advisory: a.Advisory, ShareFull: pi.full, Provider: pi.p,
		})
	}
	return crew
}
