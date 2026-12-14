// Package logx holds log redaction helpers. Nothing matching spak_/shub_
// tokens, cookies, CSRF tokens or OAuth secrets may ever be logged
// (AGENTS.md hard rule 2). Implemented on first use (M1 upstream).
package logx
