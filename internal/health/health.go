// Package health reports the installed Soloist build and when it expires.
// See docs/architecture.md §3.9.
package health

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// BuildLifetime is how long a Soloist build works before it exits with 10.
const BuildLifetime = 90 * 24 * time.Hour

// Build identifies a Soloist build.
type Build struct {
	Version string
	BuiltAt time.Time
}

// ExpiresAt is when the build stops working.
func (b Build) ExpiresAt() time.Time { return b.BuiltAt.Add(BuildLifetime) }

// Level is ok, warning (14 days left), critical (3 days left) or expired.
func (b Build) Level(now time.Time) string {
	switch left := b.ExpiresAt().Sub(now); {
	case left <= 0:
		return "expired"
	case left <= 3*24*time.Hour:
		return "critical"
	case left <= 14*24*time.Hour:
		return "warning"
	default:
		return "ok"
	}
}

var versionLine = regexp.MustCompile(`^soloist (\S{1,32}) build (\d{1,12})\b`)

// ReadBuild runs `soloist --version`.
func ReadBuild(ctx context.Context, bin string) (Build, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output() // #nosec G204 -- fixed install path, no client input
	if err != nil {
		return Build{}, fmt.Errorf("health: run soloist --version: %w", err)
	}
	return parseBuild(string(out))
}

func parseBuild(out string) (Build, error) {
	m := versionLine.FindStringSubmatch(out)
	if m == nil {
		return Build{}, fmt.Errorf("health: unrecognised soloist --version output")
	}
	sec, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return Build{}, fmt.Errorf("health: build timestamp: %w", err)
	}
	return Build{Version: m[1], BuiltAt: time.Unix(sec, 0).UTC()}, nil
}
