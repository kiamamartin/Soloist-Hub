// Package web embeds the built Svelte dashboard (web/dist) into the hub
// binary. The API serves it from M3; the dashboard itself lands in M4.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
