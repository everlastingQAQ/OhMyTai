package span

import (
	"math"
	"slices"
	"testing"
)

func TestObservationLimits(t *testing.T) {
	for _, tc := range []struct {
		r  Range
		ok bool
	}{
		{Range{1, 1}, false}, {Range{2, 1}, false},
		{Range{-1, 0}, true}, {Range{-1, 86399}, true},
		{Range{-1, 86400}, false}, {Range{math.MinInt64, math.MaxInt64}, false},
	} {
		_, fg := Foreground(tc.r, Active, Identity{App: "A", Category: Other})
		_, bg := Background(tc.r)
		_, stop := Stopped(tc.r, Paused)
		if (fg == nil) != tc.ok || (bg == nil) != tc.ok || (stop == nil) != tc.ok {
			t.Errorf("observation bounds %+v: %v %v %v", tc.r, fg, bg, stop)
		}
	}
	if !(Range{0, 25 * 3600}).Valid() {
		t.Fatal("query windows must allow a 25 hour day")
	}
}

func TestStopVocabulary(t *testing.T) {
	for code := range 256 {
		c := StopCause(code)
		v, err := Stopped(Range{0, 1}, c)
		if (err == nil) != slices.Contains(StopCauses(), c) || err == nil && (v.Kind() != Stop || v.Cause() != c || v.Identity() != (Identity{})) {
			t.Errorf("stop cause %d: %+v %v", c, v, err)
		}
	}
}

func TestConstructionAndClipping(t *testing.T) {
	id := Identity{"Editor", "learn.example", Study}
	for _, r := range []Range{{}, {2, 1}, {1, 2}} {
		v, err := Foreground(r, Active, id)
		bg, bErr := Background(r)
		stop, sErr := Stopped(r, LegacyStop)
		if !r.Valid() {
			if err == nil || bErr == nil || sErr == nil {
				t.Fatal("invalid interval accepted")
			}
			continue
		}
		if err != nil || bErr != nil || sErr != nil || v.Identity() != id || bg.Identity() != (Identity{}) || stop.Identity() != (Identity{}) || stop.Cause() != LegacyStop || bg.Cause() != 0 {
			t.Fatal("invalid identity or cause")
		}
		if _, err := Stopped(r, 0); err == nil {
			t.Fatal("missing cause accepted")
		}
		for _, kind := range []Kind{Silent, Stop, 0, 255} {
			if _, err := Foreground(r, kind, id); err == nil {
				t.Fatal("invalid foreground kind accepted")
			}
		}
		for _, bad := range []Identity{{}, {"A", "", ""}, {"A", "", "unknown"}, {"A", "URL.example", Work}, {"A", "a.example/path", Work}, {"A.exe.exe", "", Work}} {
			if _, err := Foreground(r, Active, bad); err == nil {
				t.Fatal("invalid identity accepted")
			}
		}
	}
	v, _ := Foreground(Range{0, 10}, Video, id)
	if w, ok := v.Clip(Range{4, 13}); !ok || w.Range() != (Range{4, 10}) || w.Identity() != id || v.Range().End != 10 {
		t.Fatal("invalid clip")
	}
	if _, ok := v.Clip(Range{10, 15}); ok {
		t.Fatal("adjacent observation intersected")
	}
}
