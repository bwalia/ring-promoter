package promoter

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/secretscan"
	"github.com/example/ring-promoter/internal/store"
)

// ErrSecretScanNotConfigured means the app has no secret_scanning setup (or
// no repository to scan).
var ErrSecretScanNotConfigured = errors.New("secret scanning is not configured for this app (set secret_scanning and source_repo)")

// ErrSecretScanFailed wraps a GitHub/GitLab failure (unknown ref, bad token).
var ErrSecretScanFailed = errors.New("secret scan failed")

// Scanner names recorded on a secrets scan, per source.
var secretScannerNames = map[string]string{
	config.SecretScannerBuiltin: "ringpromoter-secrets",
	config.SecretScannerGitHub:  "github-secret-scanning",
	config.SecretScannerGitLab:  "gitlab-secret-detection",
}

// secretScanClient is overridable in tests.
var secretScanClient = func(token string) *secretscan.Client { return &secretscan.Client{Token: token} }

// secretScansInFlight stops a version being scanned twice at once.
var secretScansInFlight sync.Map

// secretScanSalt keys finding fingerprints for this instance:
// RP_SECRETSCAN_SALT when set, else derived from the API token, so two
// instances' fingerprints never line up.
func (p *Promoter) secretScanSalt() []byte {
	if s := os.Getenv("RP_SECRETSCAN_SALT"); s != "" {
		return []byte(s)
	}
	sum := sha256.Sum256([]byte("ring-promoter/secretscan/" + p.cfg.APIToken))
	return sum[:]
}

// ScanSecrets runs the app's configured secrets scanner for one version and
// records the result in the security checkpoint's "secrets" slot, where the
// policy limits, waivers, conveyor and AI crew pick it up.
func (p *Promoter) ScanSecrets(ctx context.Context, app, version string) (store.SecurityScan, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return store.SecurityScan{}, ErrAppNotFound
	}
	version = strings.TrimSpace(version)
	if version == "" {
		return store.SecurityScan{}, fmt.Errorf("%w: version is required", ErrInvalidSecurityScan)
	}
	sc, repoURL, ok := p.cfg.SecretScanFor(ac)
	if !ok {
		return store.SecurityScan{}, ErrSecretScanNotConfigured
	}
	key := app + "@" + version
	if _, busy := secretScansInFlight.LoadOrStore(key, true); busy {
		return store.SecurityScan{}, fmt.Errorf("%w: a secret scan of %s is already running", ErrInvalidSecurityScan, key)
	}
	defer secretScansInFlight.Delete(key)

	scanner := sc.ScannerOr()
	repo, err := secretscan.ParseRepo(repoURL, sc.GitLab || scanner == config.SecretScannerGitLab)
	if err != nil {
		return store.SecurityScan{}, fmt.Errorf("%w: %v", ErrInvalidSecurityScan, err)
	}
	tokenEnv := sc.TokenEnv
	if tokenEnv == "" {
		tokenEnv = "RP_GITHUB_TOKEN"
		if repo.GitLab {
			tokenEnv = "RP_GITLAB_TOKEN"
		}
	}
	client := secretScanClient(os.Getenv(tokenEnv))
	opts := secretscan.Options{Salt: p.secretScanSalt(), AllowPaths: sc.AllowPaths, Paths: sc.Paths}
	refs := secretscan.RefCandidates(version)
	ref := refs[0]

	start := time.Now()
	var found []secretscan.Finding
	summary := ""
	switch scanner {
	case config.SecretScannerGitHub:
		found, err = client.GitHubAlerts(ctx, repo, opts)
		summary = fmt.Sprintf("GitHub secret scanning: %d open alert(s) on %s", len(found), repo.Path)
	case config.SecretScannerGitLab:
		for _, ref = range refs {
			if found, err = client.GitLabReport(ctx, repo, ref, sc.GitLabJob, opts); !secretscan.IsNotFound(err) {
				break
			}
		}
		summary = fmt.Sprintf("GitLab Secret Detection report for %s@%s: %d finding(s)", repo.Path, ref, len(found))
	default:
		var st secretscan.Stats
		for _, ref = range refs {
			if found, st, err = client.ScanArchive(ctx, repo, ref, opts); !secretscan.IsNotFound(err) {
				break
			}
		}
		summary = fmt.Sprintf("Built-in scan of %s@%s: %d file(s) scanned, %d skipped (out of scope or allowlisted), %d finding(s)", repo.Path, ref, st.Files, st.Skipped, len(found))
		if st.Truncated {
			summary += " (file cap reached: partial)"
		}
	}
	if err != nil {
		p.log.Warn("secret scan failed", "app", app, "version", version, "scanner", scanner, "error", err)
		return store.SecurityScan{}, fmt.Errorf("%w (%s, %s@%s): %v", ErrSecretScanFailed, scanner, repo.Path, ref, err)
	}
	p.log.Info("secret scan done", "app", app, "version", version, "scanner", scanner,
		"findings", len(found), "duration_ms", time.Since(start).Milliseconds())

	findings := make([]store.SecurityFinding, 0, len(found))
	for _, f := range found {
		loc := f.File
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		if f.Masked != "" {
			loc += " (" + f.Masked + ")"
		}
		findings = append(findings, store.SecurityFinding{
			ID: f.ID(), Severity: f.Severity, Title: f.Title, Location: loc,
		})
	}
	return p.RecordSecurityScan(ctx, SecurityScanInput{
		App: app, Version: version, Kind: config.ScanSecrets,
		Scanner: secretScannerNames[scanner], Summary: summary,
		URL: strings.TrimSuffix(repoURL, ".git"), ScannedAt: time.Now().UTC(),
		Findings: findings,
	})
}

// scanSecretsOnSeed scans a freshly seeded version in the background when
// the app asks for it and the version has no secrets scan yet.
func (p *Promoter) scanSecretsOnSeed(app, version string) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return
	}
	sc, _, ok := p.cfg.SecretScanFor(ac)
	if !ok || !sc.ScansOnSeed() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if scans, err := p.store.ListSecurityScans(ctx, app, version); err == nil {
			for _, s := range scans {
				if s.Kind == config.ScanSecrets && s.Scanner == secretScannerNames[sc.ScannerOr()] {
					return
				}
			}
		}
		if _, err := p.ScanSecrets(ctx, app, version); err != nil {
			p.log.Warn("secret scan on seed failed", "app", app, "version", version, "error", err)
		}
	}()
}
