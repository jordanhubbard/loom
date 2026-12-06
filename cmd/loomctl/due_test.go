package main

import (
	"testing"
	"time"
)

func TestParseDue(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"48h":                  now.Add(48 * time.Hour),
		"3d":                   now.Add(72 * time.Hour),
		"2026-12-20":           time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC),
		"2026-12-20T09:00:00Z": time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		got, err := parseDue(in, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("parseDue(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseDue("next tuesday", now); err == nil {
		t.Error("expected an error for unparseable input")
	}
}
