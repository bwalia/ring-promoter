package secretscan

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Repo is a parsed source repository URL.
type Repo struct {
	// Host is "github.com", "gitlab.com" or a self-managed GitLab host.
	Host string
	// Path is "owner/name" (GitHub) or the full project path (GitLab).
	Path string
	// GitLab is true for GitLab hosts.
	GitLab bool
}

// ParseRepo reads https://github.com/o/r(.git), https://gitlab.com/g/sub/p
// or a self-managed GitLab URL. gitlab forces GitLab for hosts not named so.
func ParseRepo(raw string, gitlab bool) (Repo, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return Repo{}, fmt.Errorf("repository must be an http(s) URL, got %q", raw)
	}
	p := strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/")
	// Drop GitHub "/tree/<ref>/..." and GitLab "/-/..." browse suffixes.
	if i := strings.Index(p, "/-/"); i >= 0 {
		p = p[:i]
	}
	if i := strings.Index(p, "/tree/"); i >= 0 {
		p = p[:i]
	}
	isGitLab := gitlab || strings.Contains(u.Host, "gitlab")
	if !isGitLab && strings.Count(p, "/") != 1 {
		return Repo{}, fmt.Errorf("GitHub repository must be owner/name, got %q", p)
	}
	if p == "" {
		return Repo{}, fmt.Errorf("repository URL has no path: %q", raw)
	}
	return Repo{Host: u.Host, Path: p, GitLab: isGitLab}, nil
}

var (
	reShaVersion   = regexp.MustCompile(`^sha-([0-9a-f]{7,40})$`)
	reTrailingSha  = regexp.MustCompile(`[-+.]g?([0-9a-f]{7,40})$`)
	reHasHexLetter = regexp.MustCompile(`[a-f]`)
)

// RefFor maps a release version to a git ref: image-style "sha-abc1234"
// becomes the commit, anything else is used as the tag.
func RefFor(version string) string { return RefCandidates(version)[0] }

// RefCandidates lists the git refs a release version may name, most likely
// first: "sha-abc1234" is that commit; "1.6.0-0de4760" (semver plus a short
// commit, as many builds tag images) is tried as a tag, then as the commit.
func RefCandidates(version string) []string {
	if m := reShaVersion.FindStringSubmatch(version); m != nil {
		return []string{m[1]}
	}
	out := []string{version}
	if m := reTrailingSha.FindStringSubmatch(version); m != nil && reHasHexLetter.MatchString(m[1]) {
		out = append(out, m[1])
	}
	return out
}

// IsNotFound reports a 404 from GitHub or GitLab.
func IsNotFound(err error) bool {
	var h *HTTPError
	return errors.As(err, &h) && h.Status == 404
}

// Client fetches repository content and platform scan results.
type Client struct {
	HTTP *http.Client
	// Token authenticates to GitHub or GitLab (may be empty for public repos
	// when fetching archives; platform scan results always need one).
	Token string
	// MaxArchiveBytes caps the download (default 200 MiB).
	MaxArchiveBytes int64
	// MaxFiles caps files scanned (default 20000).
	MaxFiles int
	// APIBase overrides the API root (tests).
	APIBase string
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (c *Client) apiBase(r Repo) string {
	if c.APIBase != "" {
		return strings.TrimSuffix(c.APIBase, "/")
	}
	if r.GitLab {
		return "https://" + r.Host + "/api/v4"
	}
	if r.Host == "github.com" {
		return "https://api.github.com"
	}
	return "https://" + r.Host + "/api/v3" // GitHub Enterprise Server
}

func (c *Client) get(ctx context.Context, r Repo, u string, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ring-promoter-secretscan")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if c.Token != "" {
		if r.GitLab {
			req.Header.Set("PRIVATE-TOKEN", c.Token)
		} else {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
	}
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		res.Body.Close()
		return nil, &HTTPError{Status: res.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	return res, nil
}

// HTTPError is a non-2xx answer from GitHub or GitLab.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	switch e.Status {
	case 401, 403:
		return fmt.Sprintf("HTTP %d: the token cannot read this (missing, expired, or lacking scope)", e.Status)
	case 404:
		return "HTTP 404: repository, ref or report not found (or private and no token)"
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body)
}

// ScanArchive downloads the repository at ref and runs the built-in rules on
// every file. Stats reports what was read.
func (c *Client) ScanArchive(ctx context.Context, r Repo, ref string, o Options) ([]Finding, Stats, error) {
	var u string
	if r.GitLab {
		u = fmt.Sprintf("%s/projects/%s/repository/archive.tar.gz?sha=%s", c.apiBase(r), url.PathEscape(r.Path), url.QueryEscape(ref))
	} else {
		u = fmt.Sprintf("%s/repos/%s/tarball/%s", c.apiBase(r), r.Path, url.PathEscape(ref))
	}
	res, err := c.get(ctx, r, u, "")
	if err != nil {
		return nil, Stats{}, err
	}
	defer res.Body.Close()
	max := c.MaxArchiveBytes
	if max <= 0 {
		max = 200 << 20
	}
	limited := &countingReader{r: io.LimitReader(res.Body, max+1)}
	gz, err := gzip.NewReader(limited)
	if err != nil {
		return nil, Stats{}, fmt.Errorf("archive is not gzip: %w", err)
	}
	maxFiles := c.MaxFiles
	if maxFiles <= 0 {
		maxFiles = 20000
	}
	tr := tar.NewReader(gz)
	var all []Finding
	var st Stats
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if limited.n > max {
				return nil, st, fmt.Errorf("archive larger than %d MiB", max>>20)
			}
			return nil, st, fmt.Errorf("read archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		// Both platforms prefix entries with one top-level directory.
		name := h.Name
		if i := strings.Index(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		if name == "" {
			continue
		}
		if st.Files >= maxFiles {
			st.Truncated = true
			break
		}
		if o.Skipped(name) {
			st.Skipped++
			continue
		}
		st.Files++
		fs, err := ScanFile(name, tr, o)
		if err != nil {
			return nil, st, err
		}
		all = append(all, fs...)
	}
	st.Bytes = limited.n
	return Dedupe(all), st, nil
}

// Stats describes a built-in scan.
type Stats struct {
	Files     int   `json:"files"`
	Skipped   int   `json:"skipped"`
	Bytes     int64 `json:"bytes"`
	Truncated bool  `json:"truncated,omitempty"`
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// GitHubAlerts imports open GitHub secret-scanning alerts. Alerts are
// repository-wide (GitHub scans every branch and the history), so they apply
// to whatever version is being judged. Needs a token with secret-scanning
// read access ("Secret scanning alerts: read").
func (c *Client) GitHubAlerts(ctx context.Context, r Repo, o Options) ([]Finding, error) {
	if r.GitLab {
		return nil, errors.New("GitHub secret scanning needs a GitHub repository")
	}
	var out []Finding
	for page := 1; page <= 10; page++ {
		u := fmt.Sprintf("%s/repos/%s/secret-scanning/alerts?state=open&per_page=100&page=%d", c.apiBase(r), r.Path, page)
		res, err := c.get(ctx, r, u, "application/vnd.github+json")
		if err != nil {
			return nil, err
		}
		var alerts []struct {
			Number                int    `json:"number"`
			SecretType            string `json:"secret_type"`
			SecretTypeDisplayName string `json:"secret_type_display_name"`
			Secret                string `json:"secret"`
			Validity              string `json:"validity"`
			HTMLURL               string `json:"html_url"`
			FirstLocation         *struct {
				Type    string `json:"type"`
				Details struct {
					Path      string `json:"path"`
					StartLine int    `json:"start_line"`
				} `json:"details"`
			} `json:"first_location_detected"`
		}
		err = json.NewDecoder(res.Body).Decode(&alerts)
		res.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decode GitHub alerts: %w", err)
		}
		for _, a := range alerts {
			sev := Critical
			if a.Validity == "inactive" {
				sev = Medium
			}
			title := a.SecretTypeDisplayName
			if title == "" {
				title = a.SecretType
			}
			f := Finding{
				Rule: "github-" + a.SecretType, Title: title + " (GitHub alert #" + fmt.Sprint(a.Number) + ")",
				Severity: sev, Masked: Mask(a.Secret),
				// The alert number is GitHub's own identity for this secret.
				Fingerprint: fmt.Sprintf("gh%d", a.Number),
			}
			if a.FirstLocation != nil && a.FirstLocation.Type == "commit" {
				f.File, f.Line = a.FirstLocation.Details.Path, a.FirstLocation.Details.StartLine
			} else {
				f.File = a.HTMLURL
			}
			out = append(out, f)
		}
		if len(alerts) < 100 {
			break
		}
	}
	return Dedupe(out), nil
}

// GitLabReport imports GitLab Secret Detection's report
// (gl-secret-detection-report.json) from the newest successful pipeline for
// ref, via the job-artifacts API. job is the CI job name (default
// "secret_detection"). Needs a token with read_api.
func (c *Client) GitLabReport(ctx context.Context, r Repo, ref, job string, o Options) ([]Finding, error) {
	if !r.GitLab {
		return nil, errors.New("GitLab secret detection needs a GitLab project")
	}
	if job == "" {
		job = "secret_detection"
	}
	u := fmt.Sprintf("%s/projects/%s/jobs/artifacts/%s/raw/gl-secret-detection-report.json?job=%s",
		c.apiBase(r), url.PathEscape(r.Path), url.PathEscape(ref), url.QueryEscape(job))
	res, err := c.get(ctx, r, u, "")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var rep struct {
		Vulnerabilities []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Severity string `json:"severity"`
			// raw_source_code_extract holds the secret itself; it is only
			// used to compute the mask and fingerprint, never stored.
			RawExtract string `json:"raw_source_code_extract"`
			Location   struct {
				File      string `json:"file"`
				StartLine int    `json:"start_line"`
			} `json:"location"`
			Identifiers []struct {
				Type  string `json:"type"`
				Value string `json:"value"`
			} `json:"identifiers"`
		} `json:"vulnerabilities"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 50<<20)).Decode(&rep); err != nil {
		return nil, fmt.Errorf("decode GitLab report: %w", err)
	}
	var out []Finding
	for _, v := range rep.Vulnerabilities {
		rule := "gitlab-secret"
		for _, id := range v.Identifiers {
			if id.Type == "gitleaks_rule_id" || strings.HasSuffix(id.Type, "_rule_id") {
				rule = "gitlab-" + strings.ToLower(id.Value)
				break
			}
		}
		sev := strings.ToLower(v.Severity)
		switch sev {
		case "critical", "high", "medium", "low":
		case "info", "unknown", "":
			sev = Medium
		default:
			sev = High
		}
		fp := Fingerprint(o.Salt, rule, v.RawExtract)
		if v.RawExtract == "" {
			fp = Fingerprint(o.Salt, rule, v.ID)
		}
		out = append(out, Finding{
			Rule: rule, Title: v.Name, Severity: sev,
			File: v.Location.File, Line: v.Location.StartLine,
			Masked: Mask(v.RawExtract), Fingerprint: fp,
		})
	}
	return Dedupe(out), nil
}
