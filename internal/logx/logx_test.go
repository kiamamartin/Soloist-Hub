package logx

import (
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"soloist key", "key spak_abc123XYZ_-, done", "key …redacted…, done"},
		{"hub token", "token shub_deadbeef42", "token …redacted…"},
		{"bearer", "Authorization: Bearer abc.def", "Authorization: Bearer …redacted…"},
		{"clean", "nothing secret here", "nothing secret here"},
		{"oauth url", "/oauth/callback?code=AQabc-1&state=xyz", "/oauth/callback?code=…redacted…&state=…redacted…"},
		{"oauth json", `{"refresh_token":"AQabc","x":1}`, `{"refresh_token":"…redacted…","x":1}`},
		{"multiple", "spak_one and shub_two", "…redacted… and …redacted…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Redact(tt.in); got != tt.want {
				t.Fatalf("Redact(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestRedactValue(t *testing.T) {
	got := RedactValue(struct{ K string }{K: "spak_hidden"})
	if strings.Contains(got, "spak_hidden") {
		t.Fatalf("RedactValue leaked secret: %q", got)
	}
}
