package health

import (
	"testing"
	"time"
)

func TestParseBuild(t *testing.T) {
	b, err := parseBuild("soloist 2.0.0.27 build 1797249675 (20261214) (gabc) (linux/x86_64)\n")
	if err != nil || b.Version != "2.0.0.27" || b.BuiltAt.Unix() != 1_797_249_675 {
		t.Fatalf("%+v, %v", b, err)
	}
	for _, bad := range []string{"", "soloist", "evil 1 build 2", "soloist 1 build x"} {
		if _, err := parseBuild(bad); err == nil {
			t.Errorf("parseBuild(%q) succeeded", bad)
		}
	}
}

func TestLevel(t *testing.T) {
	b := Build{BuiltAt: time.Unix(0, 0)}
	const day = 24 * time.Hour
	for left, want := range map[time.Duration]string{20 * day: "ok", 14 * day: "warning", 3 * day: "critical", 0: "expired", -day: "expired"} {
		if got := b.Level(b.ExpiresAt().Add(-left)); got != want {
			t.Errorf("%v left: %s, want %s", left, got, want)
		}
	}
}
