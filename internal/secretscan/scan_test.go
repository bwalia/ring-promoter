package secretscan

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Fixture secrets are assembled at run time so secret scanners (including
// this one, run on this repo) do not flag the test file. All are fake.
var (
	fakeGitHub  = "gh" + "p_" + strings.Repeat("aB3dE5", 6)
	fakeAWS     = "AK" + "IA" + "QWERTYUIOPASDFGH"
	fakeAnth    = "sk-" + "ant-api03-" + strings.Repeat("Zq9_x", 9)
	fakeGitLab  = "gl" + "pat-" + strings.Repeat("Ab1-", 6)
	fakeKey     = "-----BEGIN " + "RSA PRIVATE KEY-----"
	fakeEntropy = "Xk9#mP2qvL7qR4tW8zN3" // high-entropy generic value
)

var salt = []byte("test-salt")

func scan(t *testing.T, file, content string) []Finding {
	t.Helper()
	fs, err := ScanFile(file, strings.NewReader(content), Options{Salt: salt})
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func rules(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	return out
}

func TestProviderRules(t *testing.T) {
	src := strings.Join([]string{
		`token: "` + fakeGitHub + `"`,
		`aws_key = ` + fakeAWS,
		`ANTHROPIC=` + fakeAnth,
		`GL=` + fakeGitLab,
		fakeKey,
		`db: postgres://app:` + "s3cr3t" + `Passw0rd@db.internal:5432/app`,
	}, "\n")
	fs := scan(t, "config/app.env", src)
	got := strings.Join(rules(fs), ",")
	for _, want := range []string{"github-pat", "aws-access-key", "anthropic-key", "gitlab-pat", "private-key", "url-credentials"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "generic-secret") {
		t.Errorf("a line a provider rule matched must not be reported again as generic: %s", got)
	}
	for _, f := range fs {
		if f.Severity == "" || f.Line == 0 || f.File != "config/app.env" {
			t.Errorf("incomplete finding %+v", f)
		}
		if strings.Contains(f.Masked, fakeGitHub[6:30]) || strings.Contains(f.Masked, "s3cr3tPassw0rd") {
			t.Errorf("mask leaks the secret: %q", f.Masked)
		}
	}
}

func TestGenericEntropyAndPlaceholders(t *testing.T) {
	fs := scan(t, "app.yaml", `client_secret: "`+fakeEntropy+`"`) // ringpromoter:allow
	if len(fs) != 1 || fs[0].Rule != "generic-secret" || fs[0].Severity != Medium {
		t.Fatalf("want one medium generic finding, got %+v", fs)
	}
	for _, line := range []string{
		`password: "changeme-please1"`,
		`api_key: "${API_KEY_FROM_ENV}"`,
		`token: "aaaaaaaaaaaaaaaa"`, // low entropy
		`password: "insecure-dev-secret-change-me"`,
		`db: postgres://app:` + "${DB_PASSWORD}" + `@db:5432/app`,
		`db: postgres://user:` + "hunter2x" + `@db.example.com/app`,
		`token = "$(cat /run/secrets/token)"`,
		`secret: "<your-secret-here>"`,
		`password: "` + fakeEntropy + `" # ringpromoter:allow`,
	} {
		if fs := scan(t, "app.yaml", line); len(fs) != 0 {
			t.Errorf("%q should not be reported, got %+v", line, fs)
		}
	}
}

func TestAllowPathsAndBinary(t *testing.T) {
	if fs := scan(t, "internal/x/testdata/keys.txt", fakeKey); len(fs) != 0 {
		t.Errorf("testdata is allowlisted by default, got %+v", fs)
	}
	if fs := scan(t, "web/node_modules/pkg/index.js", fakeKey); len(fs) != 0 {
		t.Errorf("node_modules is allowlisted, got %+v", fs)
	}
	if fs := scan(t, "bin/tool", "\x00\x01"+fakeKey); len(fs) != 0 {
		t.Errorf("binary files are skipped, got %+v", fs)
	}
	scoped := Options{Paths: []string{"hello-java/**"}}
	if scoped.Skipped("hello-java/src/Main.java") || !scoped.Skipped("other-app/main.go") {
		t.Error("include paths must scope a monorepo scan")
	}
	o := Options{AllowPaths: []string{"docs/**"}}
	if !o.Skipped("docs/a/b.md") || o.Skipped("src/main.go") {
		t.Error("custom allowlist globbing is wrong")
	}
}

func TestFingerprintStableAndSalted(t *testing.T) {
	a := scan(t, "a.env", "X="+fakeAWS)[0]
	b := scan(t, "deep/b.env", "Y="+fakeAWS)[0]
	if a.Fingerprint != b.Fingerprint || a.ID() != b.ID() {
		t.Error("same secret must fingerprint the same across files")
	}
	if Fingerprint([]byte("other"), "aws-access-key", fakeAWS) == a.Fingerprint {
		t.Error("a different salt must change the fingerprint")
	}
	if strings.Contains(a.ID(), fakeAWS) {
		t.Error("the id must not contain the secret")
	}
}

func TestParseRepoAndRef(t *testing.T) {
	r, err := ParseRepo("https://github.com/bwalia/workflow-examples/tree/main/hello-java", false)
	if err != nil || r.Path != "bwalia/workflow-examples" || r.GitLab {
		t.Fatalf("github: %+v %v", r, err)
	}
	r, err = ParseRepo("https://gitlab.example.com/group/sub/proj.git", true)
	if err != nil || r.Path != "group/sub/proj" || !r.GitLab {
		t.Fatalf("gitlab: %+v %v", r, err)
	}
	if RefFor("sha-1a2b3c4") != "1a2b3c4" || RefFor("v1.2.3") != "v1.2.3" {
		t.Error("RefFor")
	}
	for v, want := range map[string]string{
		"1.6.0-0de4760":   "1.6.0-0de4760,0de4760",
		"v2.0.1+g9f8e7d6": "v2.0.1+g9f8e7d6,9f8e7d6",
		"v1.2.3-1234567":  "v1.2.3-1234567", // all digits: a build number, not a commit
		"release-2026":    "release-2026",
	} {
		if got := strings.Join(RefCandidates(v), ","); got != want {
			t.Errorf("RefCandidates(%q) = %s, want %s", v, got, want)
		}
	}
}

func tarball(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: "repo-abc123/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestScanArchiveGitHub(t *testing.T) {
	arc := tarball(t, map[string]string{
		"src/main.go":          "package main\nconst k = \"" + fakeGitHub + "\"\n",
		"src/testdata/fake.go": "const k = \"" + fakeGitHub + "\"\n",
		"README.md":            "nothing here\n",
	})
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_, _ = w.Write(arc)
	}))
	defer srv.Close()
	c := &Client{APIBase: srv.URL, Token: "t0k"}
	fs, st, err := c.ScanArchive(context.Background(), Repo{Host: "github.com", Path: "o/r"}, "v1.0.0", Options{Salt: salt})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/repos/o/r/tarball/v1.0.0" || gotAuth != "Bearer t0k" {
		t.Errorf("request %s auth %q", gotPath, gotAuth)
	}
	if len(fs) != 1 || fs[0].File != "src/main.go" || fs[0].Line != 2 {
		t.Fatalf("want the one finding in src/main.go:2, got %+v", fs)
	}
	if st.Files != 2 || st.Skipped != 1 {
		t.Errorf("stats %+v", st)
	}
}

func TestGitHubAlertsAndGitLabReport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/secret-scanning/alerts"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"number": 7, "secret_type": "github_personal_access_token", "secret_type_display_name": "GitHub PAT",
				"secret": fakeGitHub, "validity": "active",
				"first_location_detected": map[string]any{"type": "commit", "details": map[string]any{"path": "a.py", "start_line": 3}},
			}})
		case strings.Contains(r.URL.Path, "/jobs/artifacts/"):
			if r.Header.Get("PRIVATE-TOKEN") != "gl" || r.URL.Query().Get("job") != "secret_detection" {
				w.WriteHeader(403)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"vulnerabilities": []map[string]any{{
				"id": "x", "name": "AWS access token", "severity": "Critical", "raw_source_code_extract": fakeAWS,
				"location":    map[string]any{"file": "deploy/.env", "start_line": 4},
				"identifiers": []map[string]any{{"type": "gitleaks_rule_id", "value": "AWS"}},
			}}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	gh, err := (&Client{APIBase: srv.URL, Token: "t"}).GitHubAlerts(context.Background(), Repo{Host: "github.com", Path: "o/r"}, Options{Salt: salt})
	if err != nil || len(gh) != 1 || gh[0].Severity != Critical || gh[0].File != "a.py" || gh[0].ID() != "secret/github-github_personal_access_token/gh7" {
		t.Fatalf("github alerts: %+v %v", gh, err)
	}
	if strings.Contains(gh[0].Masked, fakeGitHub[4:30]) {
		t.Error("GitHub alert secret leaked into the mask")
	}
	gl, err := (&Client{APIBase: srv.URL, Token: "gl"}).GitLabReport(context.Background(), Repo{Host: "gitlab.com", Path: "g/p", GitLab: true}, "v1", "", Options{Salt: salt})
	if err != nil || len(gl) != 1 || gl[0].Rule != "gitlab-aws" || gl[0].Severity != Critical || gl[0].Line != 4 {
		t.Fatalf("gitlab report: %+v %v", gl, err)
	}
	if _, err := (&Client{APIBase: srv.URL, Token: "bad"}).GitLabReport(context.Background(), Repo{Host: "gitlab.com", Path: "g/p", GitLab: true}, "v1", "", Options{}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("a bad token should explain itself, got %v", err)
	}
}
