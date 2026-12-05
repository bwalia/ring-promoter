package promoter

import "regexp"

// Prompt redaction. Everything the crew reviews passes through scrubSecrets
// before it reaches ANY provider; providers configured with share: redacted
// (the default for third-party OpenAI-compatible APIs) also lose URLs,
// hostnames, IP addresses and email addresses.

var (
	reSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`sk-(ant-)?[A-Za-z0-9_\-]{16,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`), // JWT
		regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key)\s*[=:]\s*\S+`),   // key=value
		regexp.MustCompile(`://[^/\s:@]+:[^/\s@]+@`),                                        // creds in URLs
		regexp.MustCompile(`\b[A-Za-z0-9+/]{40,}={0,2}`),                                    // long base64 blobs
	}
	reRedactURL   = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>)]+`)
	reRedactEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	reRedactIP    = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d+)?\b`)
	reRedactHost  = regexp.MustCompile(`\b([a-z0-9-]+\.)+(com|net|org|io|dev|app|cloud|co|uk|de|eu|ai|internal|local|svc)\b`)
)

// scrubSecrets removes anything that looks like a credential.
func scrubSecrets(s string) string {
	for _, re := range reSecretPatterns {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			if re == reSecretPatterns[7] {
				return "://<credentials>@"
			}
			return "<secret>"
		})
	}
	return s
}

// redactPrompt prepares text for a provider: secrets always go; URLs, hosts,
// IPs and emails go too when the provider is not trusted with full data.
func redactPrompt(s string, full bool) string {
	s = scrubSecrets(s)
	if full {
		return s
	}
	s = reRedactURL.ReplaceAllString(s, "<url>")
	s = reRedactEmail.ReplaceAllString(s, "<email>")
	s = reRedactIP.ReplaceAllString(s, "<ip>")
	s = reRedactHost.ReplaceAllString(s, "<host>")
	return s
}
