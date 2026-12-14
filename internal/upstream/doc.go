// Package upstream is the client for Soloist's loopback-only WebSocket
// (ws://127.0.0.1:9090): connect, reconnect with backoff, typed event
// decode, and resync on reconnect. Implemented in M1; see
// docs/architecture.md §3.1. It must never be reachable beyond loopback
// and never proxy raw client frames (AGENTS.md hard rule 1).
package upstream
