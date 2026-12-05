package config

import (
	"fmt"
	"slices"
	"strings"
)

// Secret scanners an operator can choose.
const (
	// SecretScannerBuiltin is Ring Promoter's own scanner: it downloads the
	// repository at the release's tag (GitHub or GitLab) and scans every file.
	SecretScannerBuiltin = "builtin"
	// SecretScannerGitHub imports GitHub secret scanning's open alerts.
	SecretScannerGitHub = "github"
	// SecretScannerGitLab imports GitLab Secret Detection's CI report for the
	// release's ref.
	SecretScannerGitLab = "gitlab"
)

// SecretScanners lists the valid scanner values.
var SecretScanners = []string{SecretScannerBuiltin, SecretScannerGitHub, SecretScannerGitLab}

// SecretScanConfig turns on secret scanning for an app (or, at the top level,
// for every app with a source_repo). Results land in the security
// checkpoint's "secrets" slot, so policy limits and waivers apply unchanged.
type SecretScanConfig struct {
	// Scanner is builtin (default), github or gitlab.
	Scanner string `yaml:"scanner"`
	// Repo overrides the app's source_repo.
	Repo string `yaml:"repo"`
	// GitLab marks a self-managed GitLab host whose name does not say so.
	GitLab bool `yaml:"gitlab"`
	// TokenEnv names the env var with the GitHub/GitLab token. Defaults to
	// RP_GITHUB_TOKEN for GitHub and RP_GITLAB_TOKEN for GitLab.
	TokenEnv string `yaml:"token_env"`
	// Paths limits the built-in scanner to these globs — an app living in a
	// monorepo ("hello-java/**"). Empty scans the whole repository.
	Paths []string `yaml:"paths"`
	// AllowPaths are glob patterns the built-in scanner skips ("docs/**").
	// Empty keeps the defaults (node_modules, vendor, testdata, fixtures…).
	AllowPaths []string `yaml:"allow_paths"`
	// GitLabJob is the CI job that produces gl-secret-detection-report.json
	// (default "secret_detection").
	GitLabJob string `yaml:"gitlab_job"`
	// OnSeed scans each new version when it is seeded (default true), so the
	// result is ready before it reaches a guarded ring.
	OnSeed *bool `yaml:"on_seed"`
	// Disabled turns an inherited top-level setting off for one app.
	Disabled bool `yaml:"disabled"`
}

// ScannerOr returns the scanner, defaulting to builtin.
func (s *SecretScanConfig) ScannerOr() string {
	if s == nil || s.Scanner == "" {
		return SecretScannerBuiltin
	}
	return strings.ToLower(s.Scanner)
}

// ScansOnSeed reports whether new versions are scanned automatically.
func (s *SecretScanConfig) ScansOnSeed() bool { return s != nil && (s.OnSeed == nil || *s.OnSeed) }

// SecretScanFor resolves an app's secret-scanning setup: its own block, else
// the top-level one, with the repository defaulting to source_repo. ok is
// false when scanning is off or there is no repository to scan.
func (c *Config) SecretScanFor(a AppConfig) (SecretScanConfig, string, bool) {
	sc := a.SecretScanning
	if sc == nil {
		sc = c.SecretScanning
	}
	if sc == nil || sc.Disabled {
		return SecretScanConfig{}, "", false
	}
	repo := sc.Repo
	if repo == "" {
		repo = a.SourceRepo
	}
	if repo == "" {
		return SecretScanConfig{}, "", false
	}
	return *sc, repo, true
}

func (s *SecretScanConfig) validate(where string) error {
	if s == nil {
		return nil
	}
	if !slices.Contains(SecretScanners, s.ScannerOr()) {
		return fmt.Errorf("%s scanner %q is unknown (want one of %s)", where, s.Scanner, strings.Join(SecretScanners, ", "))
	}
	if s.Repo != "" && !validHTTPURL(s.Repo) {
		return fmt.Errorf("%s repo %q is not an absolute http(s) URL", where, s.Repo)
	}
	return nil
}
