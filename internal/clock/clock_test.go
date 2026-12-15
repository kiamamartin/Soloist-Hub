package clock

import (
	"testing"
	"time"
)

func TestFake(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	f := NewFake(start)
	if !f.Now().Equal(start) {
		t.Fatalf("Now() = %v, want %v", f.Now(), start)
	}
	f.Advance(90 * time.Second)
	if got := f.Now(); !got.Equal(start.Add(90 * time.Second)) {
		t.Fatalf("after Advance Now() = %v", got)
	}
	later := start.Add(time.Hour)
	f.Set(later)
	if !f.Now().Equal(later) {
		t.Fatalf("after Set Now() = %v, want %v", f.Now(), later)
	}
}

func TestReal(t *testing.T) {
	r := Real{}
	if r.Now().IsZero() {
		t.Fatal("Real.Now() returned zero time")
	}
}
