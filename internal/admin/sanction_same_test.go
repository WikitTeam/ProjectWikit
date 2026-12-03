package admin

import (
	"testing"
	"time"
)

func TestSameMinute(t *testing.T) {
	at := time.Date(2026, 12, 6, 5, 21, 12, 345, time.UTC)
	minute := time.Date(2026, 12, 6, 5, 21, 0, 0, time.UTC)
	later := minute.Add(time.Minute)
	cases := []struct {
		a, b *time.Time
		want bool
	}{
		{nil, nil, true},
		{&at, nil, false},
		{nil, &at, false},
		{&at, &minute, true},
		{&at, &later, false},
	}
	for _, c := range cases {
		if got := sameMinute(c.a, c.b); got != c.want {
			t.Errorf("sameMinute(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestSameText(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"spam", "spam", true},
		{"spam\r\nagain", "spam\nagain", true},
		{" spam ", "spam", true},
		{"spam", "flood", false},
	}
	for _, c := range cases {
		if got := sameText(c.a, c.b); got != c.want {
			t.Errorf("sameText(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
