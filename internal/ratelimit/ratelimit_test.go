package ratelimit

import (
	"strconv"
	"testing"
	"time"

	"soloist-hub/internal/clock"
)

func TestLimiterBurstAndRefill(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(0))
	l := New(clk, 30, 5) // one every 2 s
	for i := range 5 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("burst request %d refused", i)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait != 2*time.Second {
		t.Fatalf("ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("keys share a bucket")
	}
	clk.Advance(2 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("not refilled")
	}
	clk.Advance(time.Hour)
	n := 0
	for ok, _ := l.Allow("a"); ok; ok, _ = l.Allow("a") {
		n++
	}
	if n != 5 {
		t.Fatalf("burst after an idle hour = %d, want 5", n)
	}
}

func TestLimiterMemoryIsBounded(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(0))
	l := New(clk, 60, 1)
	for i := range maxKeys {
		l.Allow(strconv.Itoa(i))
	}
	if ok, _ := l.Allow("new"); ok || len(l.buckets) > maxKeys {
		t.Fatalf("ok=%v keys=%d", ok, len(l.buckets))
	}
	clk.Advance(time.Second)
	if ok, _ := l.Allow("new"); !ok || len(l.buckets) != 1 {
		t.Fatalf("ok=%v keys=%d after refill", ok, len(l.buckets))
	}
}

func TestLockoutDoubles(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_700_000_000_000))
	l := NewLockout(clk)
	strike := func() time.Duration {
		for range lockoutFailures {
			if l.Blocked("ip") != 0 {
				t.Fatal("blocked early")
			}
			l.Fail("ip")
		}
		wait := l.Blocked("ip")
		clk.Advance(wait)
		return wait
	}
	for _, want := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
		if got := strike(); got != want*time.Minute {
			t.Fatalf("lockout = %v, want %v", got, want*time.Minute)
		}
	}
	clk.Advance(3 * time.Hour)
	if got := strike(); got != time.Minute {
		t.Fatalf("lockout after a quiet spell = %v", got)
	}
	// Occasional typos never add up.
	for range 20 {
		l.Fail("typo")
		clk.Advance(30 * time.Second)
		if l.Blocked("typo") != 0 {
			t.Fatal("slow failures locked out")
		}
	}
}
