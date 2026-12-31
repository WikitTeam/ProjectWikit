package throttle

import (
	"testing"
	"time"
)

func TestTakeStopsAtTheLimit(t *testing.T) {
	w := New(2, time.Minute)
	now := time.Unix(1000, 0)
	for i, want := range []bool{true, true, false} {
		if got := w.Take("a", now); got != want {
			t.Errorf("Take #%d = %v, want %v", i+1, got, want)
		}
	}
}

func TestTakeAllowsAgainAfterTheSpan(t *testing.T) {
	w := New(1, time.Minute)
	now := time.Unix(1000, 0)
	w.Take("a", now)
	if got := w.Take("a", now.Add(time.Minute)); !got {
		t.Errorf("Take after span = false, want true")
	}
}

func TestKeysAreCountedApart(t *testing.T) {
	w := New(1, time.Minute)
	now := time.Unix(1000, 0)
	w.Take("a", now)
	if got := w.Take("b", now); !got {
		t.Errorf("Take(b) = false, want true")
	}
}

func TestFullCountsAdds(t *testing.T) {
	w := New(2, time.Hour)
	now := time.Unix(1000, 0)
	w.Add("a", now)
	if w.Full("a", now) {
		t.Errorf("Full after 1 add = true, want false")
	}
	w.Add("a", now)
	if !w.Full("a", now) {
		t.Errorf("Full after 2 adds = false, want true")
	}
	if w.Full("a", now.Add(time.Hour)) {
		t.Errorf("Full after span = true, want false")
	}
}

func TestSweepDropsStaleKeys(t *testing.T) {
	w := New(1, time.Minute)
	now := time.Unix(1000, 0)
	for i := 0; i <= sweepAbove; i++ {
		w.Add(string(rune('a'+i%26))+time.Duration(i).String(), now)
	}
	w.Add("fresh", now.Add(time.Hour))
	if got := len(w.seen); got != 1 {
		t.Errorf("len(seen) after sweep = %d, want 1", got)
	}
}
