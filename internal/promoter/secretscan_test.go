package promoter

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/secretscan"
)

func fakeRepoArchive(files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: "o-r-abc/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// The built-in scanner reads the repo at the version's tag and records a
// "secrets" scan, which the security policy then judges like any other.
func TestScanSecretsFeedsTheSecurityCheckpoint(t *testing.T) {
	leak := "AK" + "IA" + "ZXCVBNMASDFGHJKL" // fake, assembled at run time
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if strings.HasSuffix(r.URL.Path, "/1.6.0-0de4760") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/v2") {
			_, _ = w.Write(fakeRepoArchive(map[string]string{"main.go": "package main\n"}))
			return
		}
		_, _ = w.Write(fakeRepoArchive(map[string]string{"deploy/app.env": "AWS_KEY=" + leak + "\n", "README.md": "hi\n"}))
	}))
	defer srv.Close()
	old := secretScanClient
	secretScanClient = func(token string) *secretscan.Client { return &secretscan.Client{APIBase: srv.URL, Token: token} }
	defer func() { secretScanClient = old }()

	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	p, _ := securityHarness(t, now, &config.SecurityPolicy{Rings: []string{"test"}, Require: []string{"secrets"}}, false)
	ctx := context.Background()
	if _, err := p.ScanSecrets(ctx, testApp, "v1"); !errors.Is(err, ErrSecretScanNotConfigured) {
		t.Fatalf("no config: want ErrSecretScanNotConfigured, got %v", err)
	}
	p.cfg.Apps[0].SourceRepo = "https://github.com/o/r"
	off := false
	p.cfg.Apps[0].SecretScanning = &config.SecretScanConfig{OnSeed: &off}

	sc, err := p.ScanSecrets(ctx, testApp, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/repos/o/r/tarball/v1" || sc.Kind != "secrets" || sc.Scanner != "ringpromoter-secrets" || sc.Critical != 1 {
		t.Fatalf("scan = %+v (path %s)", sc, gotPath)
	}
	f := sc.Findings[0]
	if !strings.HasPrefix(f.ID, "secret/aws-access-key/") || !strings.HasPrefix(f.Location, "deploy/app.env:1 (") || strings.Contains(f.Location+f.ID+sc.Summary, leak) {
		t.Fatalf("finding %+v must locate the leak without storing it", f)
	}
	ev, _ := p.EvaluateSecurity(ctx, testApp, "test", "v1")
	if ev.Verdict != SecurityNoGo || ev.Counts.Critical != 1 {
		t.Fatalf("a leaked key must block the guarded ring: %+v", ev)
	}
	// A waiver follows the secret by its fingerprint id.
	if _, err := p.CreateSecurityWaiver(ctx, testApp, f.ID, "", "rotated; history rewrite pending", "sec", time.Time{}, 7); err != nil {
		t.Fatal(err)
	}
	if ev, _ := p.EvaluateSecurity(ctx, testApp, "test", "v1"); ev.Verdict == SecurityNoGo {
		t.Fatalf("waived secret still blocks: %+v", ev)
	}
	// A semver+commit version that is not a tag falls back to the commit.
	if sc, err := p.ScanSecrets(ctx, testApp, "1.6.0-0de4760"); err != nil || gotPath != "/repos/o/r/tarball/0de4760" || sc.Critical != 1 {
		t.Fatalf("semver+sha fallback: path %s, %+v %v", gotPath, sc, err)
	}
	// A clean version passes.
	if sc, err := p.ScanSecrets(ctx, testApp, "v2"); err != nil || len(sc.Findings) != 0 {
		t.Fatalf("clean scan: %+v %v", sc, err)
	}
}

func TestSecretScanConfigValidation(t *testing.T) {
	cfg := &config.Config{SecretScanning: &config.SecretScanConfig{Scanner: "bitbucket"}}
	a := config.AppConfig{Name: "x", SourceRepo: "https://gitlab.com/g/p"}
	if _, _, ok := cfg.SecretScanFor(a); !ok {
		t.Error("top-level setting should apply to an app with a source_repo")
	}
	a.SecretScanning = &config.SecretScanConfig{Disabled: true}
	if _, _, ok := cfg.SecretScanFor(a); ok {
		t.Error("an app can opt out")
	}
}
