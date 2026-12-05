// Package secretscan is Ring Promoter's built-in secrets scanner.
//
// It finds credentials in source files with provider-specific rules first
// (GitHub, GitLab, AWS, Slack, Stripe, Anthropic, OpenAI, Google, private
// keys, JWTs, credentials in URLs), then a Shannon-entropy check on generic
// key/secret/token/password assignments.
//
// It never keeps a secret: a finding carries the rule, file, line, a masked
// preview (at most the first and last four characters) and a salted
// fingerprint. The fingerprint is stable for one value across files and
// versions, so findings deduplicate and a waiver follows one secret. Nothing
// is ever sent anywhere to test whether a key is live.
package secretscan

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Severity values match the security policy's (config.Severities).
const (
	Critical = "critical"
	High     = "high"
	Medium   = "medium"
)

// Rule is one detector. Group, when set, is the regexp group holding the
// secret value; otherwise the whole match is.
type Rule struct {
	ID       string
	Title    string
	Severity string
	Re       *regexp.Regexp
	Group    int
	// Entropy, when > 0, is the minimum Shannon entropy (bits per character)
	// the value must reach — the generic rules' false-positive guard.
	Entropy float64
}

// Rules is the built-in rule set, most specific first. A line matched by a
// provider rule is not reported again by the generic rules.
var Rules = []Rule{
	{ID: "private-key", Title: "Private key", Severity: Critical,
		Re: regexp.MustCompile(`-----BEGIN (?:RSA |EC |DSA |OPENSSH |PGP |ENCRYPTED )?PRIVATE KEY(?: BLOCK)?-----`)},
	{ID: "github-pat", Title: "GitHub token", Severity: Critical,
		Re: regexp.MustCompile(`\b(?:github_pat_[A-Za-z0-9_]{60,}|gh[pousr]_[A-Za-z0-9]{36,})\b`)},
	{ID: "gitlab-pat", Title: "GitLab token", Severity: Critical,
		Re: regexp.MustCompile(`\bgl(?:pat|dt|rt|ptt|ft|cbt|oas|soat)-[A-Za-z0-9_\-]{20,}\b`)},
	{ID: "aws-access-key", Title: "AWS access key id", Severity: Critical,
		Re: regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA)[A-Z0-9]{16}\b`)},
	{ID: "aws-secret-key", Title: "AWS secret access key", Severity: Critical, Group: 1, Entropy: 4.0,
		Re: regexp.MustCompile(`(?i)aws_?secret_?access_?key["']?\s*[:=]\s*["']?([A-Za-z0-9/+=]{40})\b`)},
	{ID: "anthropic-key", Title: "Anthropic API key", Severity: Critical,
		Re: regexp.MustCompile(`\bsk-ant-(?:api|admin)\d{2}-[A-Za-z0-9_\-]{40,}\b`)},
	{ID: "openai-key", Title: "OpenAI API key", Severity: Critical,
		Re: regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_\-]{20,}T3BlbkFJ[A-Za-z0-9_\-]{20,}\b`)},
	{ID: "stripe-key", Title: "Stripe live key", Severity: Critical,
		Re: regexp.MustCompile(`\b(?:sk|rk)_live_[A-Za-z0-9]{20,}\b`)},
	{ID: "slack-token", Title: "Slack token", Severity: Critical,
		Re: regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9\-]{10,}\b`)},
	{ID: "slack-webhook", Title: "Slack webhook", Severity: High,
		Re: regexp.MustCompile(`https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9]+`)},
	{ID: "google-api-key", Title: "Google API key", Severity: High,
		Re: regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`)},
	{ID: "jwt", Title: "JSON Web Token", Severity: High,
		Re: regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{10,}\.eyJ[A-Za-z0-9_\-]{10,}\.[A-Za-z0-9_\-]{10,}\b`)},
	{ID: "url-credentials", Title: "Credentials in a URL", Severity: High, Group: 1,
		Re: regexp.MustCompile(`[a-z][a-z0-9+.\-]*://[^/\s:@'"]+:([^/\s@'"]{6,})@[^\s'"]+`)},
	{ID: "generic-secret", Title: "High-entropy secret assignment", Severity: Medium, Group: 1, Entropy: 3.5,
		Re: regexp.MustCompile(`(?i)(?:api[_\-]?key|secret(?:[_\-]?key)?|access[_\-]?token|auth[_\-]?token|token|password|passwd|client[_\-]?secret)["']?\s*[:=]\s*["']([^"'\s]{12,})["']`)},
}

// Finding is one detected secret. The value itself is never kept.
type Finding struct {
	Rule        string `json:"rule"`
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	File        string `json:"file"`
	Line        int    `json:"line"`
	Masked      string `json:"masked"`
	Fingerprint string `json:"fingerprint"`
}

// ID is the finding's stable identity for waivers: rule plus fingerprint,
// so a waiver follows one secret wherever it moves.
func (f Finding) ID() string { return "secret/" + f.Rule + "/" + f.Fingerprint }

// Options tune a scan.
type Options struct {
	// Salt keys the fingerprints. Use a per-instance value so fingerprints
	// cannot be matched against another instance's (or a rainbow table).
	Salt []byte
	// AllowPaths are glob patterns (path.Match; "dir/**" covers a subtree)
	// whose files are skipped: fixtures, test data, vendored code.
	AllowPaths []string
	// Paths, when set, limits a scan to files matching these globs (an app in
	// a monorepo: "hello-java/**").
	Paths []string
	// MaxFileBytes skips larger files (default 1 MiB).
	MaxFileBytes int64
}

// DefaultAllowPaths are skipped unless the operator overrides the list.
var DefaultAllowPaths = []string{
	"**/node_modules/**", "**/vendor/**", "**/.git/**",
	"**/testdata/**", "**/__fixtures__/**", "**/fixtures/**",
	"**/*.min.js", "**/*.map", "**/*.lock", "**/package-lock.json", "**/go.sum",
}

// allowMarkers mark a line as deliberately containing test data.
var allowMarkers = []string{"ringpromoter:allow", "gitleaks:allow", "nosecret", "pragma: allowlist secret"}

// IsPlaceholder reports values that are documentation or templating, not
// secrets: ${VAR}, $(cmd), {{ .Values.x }}, %(x)s, <your-key>, "changeme",
// "password", runs of x or *.
func IsPlaceholder(v string) bool {
	l := strings.ToLower(v)
	if strings.ContainsAny(l, "$<>") || strings.Contains(l, "{{") || strings.Contains(l, "%(") {
		return true
	}
	if reRun.MatchString(l) {
		return true
	}
	if placeholderExact[strings.Trim(l, "-_")] {
		return true
	}
	for _, w := range placeholderWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

var reRun = regexp.MustCompile(`^(?:x{6,}|\*{4,}|•+|0{8,})$|x{6,}`)

// placeholderExact are whole values that only ever name the field.
var placeholderExact = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("password passw0rd secret pass pwd admin root token apikey api_key") {
		m[w] = true
	}
	return m
}()

var placeholderWords = []string{
	"example", "changeme", "change-me", "change_me", "replaceme", "replace-me", "replace_me",
	"placeholder", "dummy", "redacted", "not-the-", "insecure", "your-", "your_", "sample",
	"fake", "notreal", "not-real", "todo",
}

// Skipped reports whether a path is allowlisted or outside Paths.
func (o Options) Skipped(file string) bool {
	pats := o.AllowPaths
	if pats == nil {
		pats = DefaultAllowPaths
	}
	file = strings.TrimPrefix(path.Clean("/"+file), "/")
	if len(o.Paths) > 0 {
		in := false
		for _, p := range o.Paths {
			if globMatch(p, file) {
				in = true
				break
			}
		}
		if !in {
			return true
		}
	}
	for _, p := range pats {
		if globMatch(p, file) {
			return true
		}
	}
	return false
}

// globMatch is path.Match with "**" spanning any number of directories.
func globMatch(pattern, name string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := path.Match(pattern, name)
		if !ok && !strings.Contains(pattern, "/") {
			ok, _ = path.Match(pattern, path.Base(name))
		}
		return ok
	}
	re := "^" + regexp.QuoteMeta(pattern) + "$"
	re = strings.ReplaceAll(re, `\*\*/`, `(?:.*/)?`)
	re = strings.ReplaceAll(re, `/\*\*`, `(?:/.*)?`)
	re = strings.ReplaceAll(re, `\*\*`, `.*`)
	re = strings.ReplaceAll(re, `\*`, `[^/]*`)
	re = strings.ReplaceAll(re, `\?`, `[^/]`)
	ok, _ := regexp.MatchString(re, name)
	return ok
}

// ScanFile scans one file's content. Binary files (a NUL byte in the first
// 8 KiB) and allowlisted paths yield nothing.
func ScanFile(file string, r io.Reader, o Options) ([]Finding, error) {
	if o.Skipped(file) {
		return nil, nil
	}
	max := o.MaxFileBytes
	if max <= 0 {
		max = 1 << 20
	}
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, nil
	}
	head := data
	if len(head) > 8192 {
		head = head[:8192]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, nil
	}
	var out []Finding
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), int(max)+1)
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if hasAllowMarker(text) {
			continue
		}
		out = append(out, scanLine(file, line, text, o)...)
	}
	return out, sc.Err()
}

func hasAllowMarker(s string) bool {
	l := strings.ToLower(s)
	for _, m := range allowMarkers {
		if strings.Contains(l, m) {
			return true
		}
	}
	return false
}

func scanLine(file string, line int, text string, o Options) []Finding {
	var out []Finding
	taken := map[[2]int]bool{}
	specific := false
	for _, r := range Rules {
		if r.ID == "generic-secret" && specific {
			continue
		}
		for _, m := range r.Re.FindAllStringSubmatchIndex(text, -1) {
			s, e := m[0], m[1]
			if r.Group > 0 && len(m) > 2*r.Group+1 && m[2*r.Group] >= 0 {
				s, e = m[2*r.Group], m[2*r.Group+1]
			}
			value := text[s:e]
			if r.ID != "private-key" && IsPlaceholder(value) {
				continue
			}
			// Credentials in an example.com URL are documentation.
			if r.ID == "url-credentials" && strings.Contains(strings.ToLower(text[m[0]:m[1]]), "example.") {
				continue
			}
			if r.Entropy > 0 && Entropy(value) < r.Entropy {
				continue
			}
			if taken[[2]int{s, e}] {
				continue
			}
			taken[[2]int{s, e}] = true
			if r.ID != "generic-secret" {
				specific = true
			}
			out = append(out, Finding{
				Rule: r.ID, Title: r.Title, Severity: r.Severity,
				File: file, Line: line,
				Masked:      Mask(value),
				Fingerprint: Fingerprint(o.Salt, r.ID, value),
			})
		}
	}
	return out
}

// Mask keeps at most the first and last four characters, and only when the
// value is long enough that doing so still hides most of it.
func Mask(v string) string {
	n := len(v)
	switch {
	case n >= 20:
		return v[:4] + strings.Repeat("•", 8) + v[n-4:]
	case n >= 12:
		return v[:2] + strings.Repeat("•", 8) + v[n-2:]
	default:
		return strings.Repeat("•", 8)
	}
}

// Fingerprint is a salted HMAC of the rule and value, hex, 16 characters.
func Fingerprint(salt []byte, rule, value string) string {
	m := hmac.New(sha256.New, salt)
	m.Write([]byte(rule))
	m.Write([]byte{0})
	m.Write([]byte(value))
	return hex.EncodeToString(m.Sum(nil))[:16]
}

// Entropy is the Shannon entropy of s in bits per character.
func Entropy(s string) float64 {
	if s == "" {
		return 0
	}
	freq := map[rune]float64{}
	n := 0.0
	for _, r := range s {
		freq[r]++
		n++
	}
	h := 0.0
	for _, c := range freq {
		p := c / n
		h -= p * math.Log2(p)
	}
	return h
}

// Dedupe keeps one finding per (rule, fingerprint, file), the first line,
// sorted by severity then file and line.
func Dedupe(in []Finding) []Finding {
	seen := map[string]bool{}
	var out []Finding
	for _, f := range in {
		k := f.Rule + "|" + f.Fingerprint + "|" + f.File
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, f)
	}
	rank := map[string]int{Critical: 0, High: 1, Medium: 2, "low": 3}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Severity] != rank[out[j].Severity] {
			return rank[out[i].Severity] < rank[out[j].Severity]
		}
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out
}

// ScanDir scans a directory tree (a checkout) with the built-in rules.
func ScanDir(root string, o Options) ([]Finding, Stats, error) {
	var all []Finding
	var st Stats
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (d.Name() == ".git" || (Options{AllowPaths: o.AllowPaths}).Skipped(rel+"/x")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if o.Skipped(rel) {
			st.Skipped++
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		st.Files++
		found, err := ScanFile(rel, f, o)
		all = append(all, found...)
		return err
	})
	return Dedupe(all), st, err
}
