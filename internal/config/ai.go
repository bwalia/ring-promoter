package config

import (
	"fmt"
	"slices"
	"strings"
)

// Flight modes: how much of a promotion the AI crew may decide.
const (
	// FlightPilot: humans decide; AI agents advise on request only.
	FlightPilot = "pilot"
	// FlightCoPilot: AI agents review every hop; a no-go blocks unless a
	// human overrides it with a reason (recorded in history).
	FlightCoPilot = "copilot"
	// FlightAutoPilot: AI agents review every hop; a no-go blocks, and a
	// healthy landing continues onward automatically while the crew says go.
	// Production still needs the production password (auto-promote into
	// prod is never switched on implicitly).
	FlightAutoPilot = "autopilot"
)

// FlightModes lists the valid flight modes.
var FlightModes = []string{FlightPilot, FlightCoPilot, FlightAutoPilot}

// AI provider kinds.
const (
	AIKindClaude = "claude"
	AIKindOllama = "ollama"
	AIKindOpenAI = "openai" // any OpenAI-compatible chat completions API
)

// AIConfig declares the LLM providers and the agents that staff each
// checkpoint. With no providers, the top-level claude/ollama settings provide
// a single "default" provider; with no agents, a built-in crew is used.
type AIConfig struct {
	Providers []AIProviderConfig `yaml:"providers"`
	Agents    []AIAgentConfig    `yaml:"agents"`
	// DefaultFlightMode applies to apps without flight_mode. Default "pilot".
	DefaultFlightMode string `yaml:"default_flight_mode"`
	// LearnFromHistory feeds each app's recurring blockers into agent prompts
	// (in-context learning from every deployment run). Default true.
	LearnFromHistory *bool `yaml:"learn_from_history"`
}

// Learns reports whether recurring blockers feed the agents' prompts.
func (a AIConfig) Learns() bool { return a.LearnFromHistory == nil || *a.LearnFromHistory }

// AIProviderConfig is one named model endpoint.
type AIProviderConfig struct {
	Name string `yaml:"name"`
	// Kind is claude, ollama or openai (OpenAI-compatible).
	Kind  string `yaml:"kind"`
	Model string `yaml:"model"`
	// URL is the API base (ollama server, or e.g. https://api.groq.com/openai/v1).
	URL string `yaml:"url"`
	// APIKeyEnv names the environment variable holding the key/secret. The
	// value never appears in this file.
	APIKeyEnv string `yaml:"api_key_env"`
	// Share controls what review briefs this provider receives: "full" or
	// "redacted" (URLs, hostnames, IPs and emails masked). Secrets are
	// scrubbed either way. Default: redacted for openai (third-party APIs),
	// full for claude and ollama.
	Share string `yaml:"share"`
}

// SharesFull reports whether the provider receives unredacted briefs.
func (p AIProviderConfig) SharesFull() bool {
	switch p.Share {
	case "full":
		return true
	case "redacted":
		return false
	default:
		return p.Kind != AIKindOpenAI
	}
}

// AIAgentConfig is one AI agent staffing one or more DevOps levels.
type AIAgentConfig struct {
	Name string `yaml:"name"`
	// Role is a short title, e.g. "AppSec reviewer".
	Role string `yaml:"role"`
	// Provider names an AIProviderConfig ("default" = the top-level one).
	Provider string `yaml:"provider"`
	// Levels are DevOps level ids it reviews (git, cicd, docker, terraform,
	// kubernetes, metrics, error-budget). Empty = all.
	Levels []string `yaml:"levels"`
	// Instructions are appended to the agent's system prompt.
	Instructions string `yaml:"instructions"`
	// Fixer marks the agent that writes permanent fixes for blockers.
	Fixer bool `yaml:"fixer"`
	// Advisory agents never block, whatever the flight mode.
	Advisory bool `yaml:"advisory"`
}

// LevelIDs are the seven DevOps level ids.
var LevelIDs = []string{"git", "cicd", "docker", "terraform", "kubernetes", "metrics", "error-budget"}

// FlightModeFor returns an app's configured flight mode.
func (c *Config) FlightModeFor(a AppConfig) string {
	if a.FlightMode != "" {
		return a.FlightMode
	}
	if c.AI.DefaultFlightMode != "" {
		return c.AI.DefaultFlightMode
	}
	return FlightPilot
}

func (c *Config) validateAI() error {
	if m := c.AI.DefaultFlightMode; m != "" && !slices.Contains(FlightModes, m) {
		return fmt.Errorf("ai default_flight_mode %q is unknown (want %s)", m, strings.Join(FlightModes, ", "))
	}
	names := map[string]bool{"default": true}
	for i, p := range c.AI.Providers {
		if p.Name == "" {
			return fmt.Errorf("ai provider %d has no name", i+1)
		}
		if p.Name != "default" && names[p.Name] {
			return fmt.Errorf("duplicate ai provider %q", p.Name)
		}
		switch p.Kind {
		case AIKindClaude, AIKindOllama, AIKindOpenAI:
		default:
			return fmt.Errorf("ai provider %q kind %q is unknown (want claude, ollama or openai)", p.Name, p.Kind)
		}
		if p.Kind == AIKindOllama && p.URL == "" {
			return fmt.Errorf("ai provider %q (ollama) needs a url", p.Name)
		}
		if p.Share != "" && p.Share != "full" && p.Share != "redacted" {
			return fmt.Errorf("ai provider %q share %q is unknown (want full or redacted)", p.Name, p.Share)
		}
		if p.URL != "" && !validHTTPURL(p.URL) {
			return fmt.Errorf("ai provider %q url %q is not an absolute http(s) URL", p.Name, p.URL)
		}
		names[p.Name] = true
	}
	seen := map[string]bool{}
	for i, a := range c.AI.Agents {
		if a.Name == "" {
			return fmt.Errorf("ai agent %d has no name", i+1)
		}
		if seen[a.Name] {
			return fmt.Errorf("duplicate ai agent %q", a.Name)
		}
		seen[a.Name] = true
		if a.Provider != "" && !names[a.Provider] {
			return fmt.Errorf("ai agent %q references unknown provider %q", a.Name, a.Provider)
		}
		for _, l := range a.Levels {
			if !slices.Contains(LevelIDs, l) {
				return fmt.Errorf("ai agent %q references unknown level %q (want %s)", a.Name, l, strings.Join(LevelIDs, ", "))
			}
		}
	}
	for _, a := range c.Apps {
		if a.FlightMode != "" && !slices.Contains(FlightModes, a.FlightMode) {
			return fmt.Errorf("application %q flight_mode %q is unknown (want %s)", a.Name, a.FlightMode, strings.Join(FlightModes, ", "))
		}
	}
	return nil
}
