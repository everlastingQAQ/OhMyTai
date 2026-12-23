package launch

import "testing"

type counts struct{ bg, ui, helper, act, elect int }

func modes(c *counts, owned bool) Modes {
	return Modes{
		Precheck:   func() bool { return true },
		Elect:      func() (bool, error) { c.elect++; return owned, nil },
		Background: func(bool) int { c.bg++; return 0 },
		UI:         func() int { c.ui++; return 0 },
		IconHelper: func() int { c.helper++; return 0 },
		Activate:   func() (int, bool) { c.act++; return 0, false },
	}
}

// T-D4: each mode runs only its own entry.
func TestDispatchCounts(t *testing.T) {
	var c counts
	Dispatch([]string{"--ui"}, modes(&c, true))
	if c.bg != 0 || c.elect != 0 || c.ui != 1 || c.helper != 0 {
		t.Fatalf("--ui %+v", c)
	}
	c = counts{}
	Dispatch([]string{"--icon-helper"}, modes(&c, true))
	if c.bg != 0 || c.elect != 0 || c.ui != 0 || c.helper != 1 {
		t.Fatalf("--icon-helper %+v", c)
	}
	c = counts{}
	Dispatch([]string{"--background"}, modes(&c, true))
	if c.ui != 0 || c.bg != 1 || c.act != 0 {
		t.Fatalf("--background %+v", c)
	}
	c = counts{}
	Dispatch([]string{"--background"}, modes(&c, false))
	if c.ui != 0 || c.bg != 0 || c.act != 0 {
		t.Fatalf("--background with a running background %+v", c)
	}
	c = counts{}
	Dispatch(nil, modes(&c, false))
	if c.ui != 0 || c.bg != 0 || c.act != 1 {
		t.Fatalf("activate %+v", c)
	}
	c = counts{}
	Dispatch(nil, modes(&c, true))
	if c.ui != 0 || c.bg != 1 || c.act != 0 {
		t.Fatalf("first start %+v", c)
	}
	if Dispatch([]string{"--bogus"}, modes(&c, true)) != ExitUsage {
		t.Fatal("usage")
	}
}

func TestRefusedAndReelect(t *testing.T) {
	var c counts
	m := modes(&c, false)
	m.Precheck = func() bool { return false }
	if Dispatch(nil, m) != ExitRefused || c.elect != 0 {
		t.Fatal("refused")
	}
	c = counts{}
	m = modes(&c, false)
	n := 0
	m.Elect = func() (bool, error) { n++; return n == 2, nil }
	m.Activate = func() (int, bool) { c.act++; return 0, true }
	Dispatch(nil, m)
	if c.bg != 1 || c.act != 1 {
		t.Fatalf("re-election %+v", c)
	}
}

func TestSettleRunsOnlyForDoubleClick(t *testing.T) {
	oldBuild := Build
	t.Cleanup(func() { Build = oldBuild })
	Build = "0.2.0+test"

	for _, tc := range []struct {
		name      string
		args      []string
		build     string
		wantSet   int
		wantClean int
		wantKind  string
		wantExit  int
	}{
		{"plain", nil, "0.2.0+test", 1, 0, "", 0},
		{"dev", nil, "dev", 0, 0, "", 0},
		{"background", []string{"--background"}, "0.2.0+test", 0, 0, "", 0},
		{"ui", []string{"--ui"}, "0.2.0+test", 0, 0, "", 0},
		{"icon-helper", []string{"--icon-helper"}, "0.2.0+test", 0, 0, "", 0},
		{"settled", []string{"--settled"}, "0.2.0+test", 0, 1, "", 0},
		{"settled-first", []string{"--settled=first"}, "0.2.0+test", 0, 1, "first", 0},
		{"settled-update", []string{"--settled=update"}, "0.2.0+test", 0, 1, "update", 0},
		{"unknown", []string{"--settled=bad"}, "0.2.0+test", 0, 0, "", ExitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			Build = tc.build
			var set, clean int
			var c counts
			m := modes(&c, true)
			m.Settle = func() (bool, int) { set++; return true, ExitOK }
			m.CleanHome = func() { clean++ }
			got := Dispatch(tc.args, m)
			if got != tc.wantExit || set != tc.wantSet || clean != tc.wantClean || Settled != tc.wantKind {
				t.Fatalf("got exit=%d set=%d clean=%d kind=%q", got, set, clean, Settled)
			}
		})
	}
}
