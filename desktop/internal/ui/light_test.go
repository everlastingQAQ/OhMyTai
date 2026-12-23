package ui

import (
	"math"
	"testing"
	"time"
)

// The page has the same reference days (frontend/test/light.test.ts).
func TestSunOverTheYear(t *testing.T) {
	for _, c := range []struct {
		day       string
		rise, set float64
	}{
		{"2026-12-22", 7.058, 16.942},
		{"2026-03-20", 5.977, 18.023},
		{"2026-06-21", 4.790, 19.210},
		{"2026-09-23", 5.969, 18.031},
	} {
		at, err := time.Parse(time.DateOnly, c.day)
		if err != nil {
			t.Fatal(err)
		}
		if rise, set := sun(at.Add(12 * time.Hour)); math.Abs(rise-c.rise) > .002 || math.Abs(set-c.set) > .002 {
			t.Errorf("%s: %.3f to %.3f, want %.3f to %.3f", c.day, rise, set, c.rise, c.set)
		}
	}
}

func TestNightGoesByTheLocalClock(t *testing.T) {
	east := time.FixedZone("", 8*3600)
	for _, c := range []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 12, 22, 0, 0, 0, 0, east), true},
		{time.Date(2026, 12, 22, 7, 3, 0, 0, east), true},
		{time.Date(2026, 12, 22, 7, 4, 0, 0, east), false},
		{time.Date(2026, 12, 22, 16, 56, 0, 0, east), false},
		{time.Date(2026, 12, 22, 16, 57, 0, 0, east), true},
		{time.Date(2026, 6, 21, 18, 30, 0, 0, east), false},
	} {
		if got := night(c.at); got != c.want {
			t.Errorf("%s: %v, want %v", c.at.Format(time.DateTime), got, c.want)
		}
	}
}

func TestColourFromThePage(t *testing.T) {
	if r, g, b, ok := rgb("#a4d5f3"); !ok || r != 0xa4 || g != 0xd5 || b != 0xf3 {
		t.Errorf("got %x %x %x %v", r, g, b, ok)
	}
	for _, s := range []string{"", "#", "a4d5f3", "#a4d5f", "#a4d5f3f", "#a4d5g3", "#+4d5f3", "red", "#a4_5f3", "#é45f3"} {
		if _, _, _, ok := rgb(s); ok {
			t.Errorf("%q passed for a colour", s)
		}
	}
}
