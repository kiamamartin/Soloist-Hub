package logx

import (
	"fmt"
	"regexp"
)

var (
	// spak_... is a Soloist API key, shub_... a hub token (AGENTS.md rule 2).
	secretPattern = regexp.MustCompile(`s(?:pak|hub)_[A-Za-z0-9_\-]+`)
	// Bearer credentials in Authorization-style strings.
	bearerPattern = regexp.MustCompile(`(?i)\bBearer\s+\S+`)
	// OAuth values in a URL, form or JSON body.
	oauthPattern = regexp.MustCompile(`(?i)\b(code|state|code_verifier|access_token|refresh_token)(=|"\s*:\s*")[^\s&"]+`)
)

// Redact replaces the secret-looking substrings in s — Soloist API keys
// (spak_…), hub tokens (shub_…), Bearer credentials and OAuth
// parameters — with a fixed placeholder. Use it on anything that might reach a log line or an error.
func Redact(s string) string {
	s = secretPattern.ReplaceAllString(s, "…redacted…")
	s = bearerPattern.ReplaceAllString(s, "Bearer …redacted…")
	s = oauthPattern.ReplaceAllString(s, "${1}${2}…redacted…")
	return s
}

// RedactValue formats v and redacts the result. Safe for embedding arbitrary
// upstream/error data in a log message or an error string.
func RedactValue(v any) string {
	return Redact(fmt.Sprint(v))
}
