package ui

import (
	"ohmytai/desktop/internal/lang"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func chosen() Look {
	return Look{Mode: "sky", Day: Tint{Hue: 222, Rich: 100, Pane: "#a1b2c3"}, Night: Tint{Hue: 160, Rich: 80, Pane: "#010203"}}
}

func TestLookIsKeptOnlyWhenValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "look.json")
	if loadLook(path) != nil {
		t.Fatal("a choice out of nothing")
	}
	edge := Look{Mode: "night", Day: Tint{Hue: 0, Rich: 0, Pane: "#000000"}, Night: Tint{Hue: 359, Rich: 150, Pane: "#FFffFF"}}
	dusk := chosen()
	dusk.Mode = "dusk"
	for _, l := range []Look{chosen(), dusk, edge} {
		if !saveLook(path, l) {
			t.Fatal("refused", l)
		}
		if got := loadLook(path); got == nil || *got != l {
			t.Fatal(got, l)
		}
	}
	for _, spoil := range []func(*Look){
		func(l *Look) { l.Mode = "" }, func(l *Look) { l.Mode = "Day" }, func(l *Look) { l.Mode = "noon" },
		func(l *Look) { l.Day.Hue = 360 }, func(l *Look) { l.Night.Hue = -1 },
		func(l *Look) { l.Day.Rich = 151 }, func(l *Look) { l.Night.Rich = -1 },
		func(l *Look) { l.Day.Pane = "" }, func(l *Look) { l.Night.Pane = "#12345" },
	} {
		l := chosen()
		spoil(&l)
		if saveLook(path, l) || *loadLook(path) != edge {
			t.Error("saved", l)
		}
	}
	good, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(good), `{"version":1,"mode":"night","day":{`) {
		t.Fatal(string(good), err)
	}
	for _, bad := range []string{
		"", "{", strings.Replace(string(good), `"version":1`, `"version":2`, 1), strings.Replace(string(good), `"version":1,`, ``, 1),
		strings.Replace(string(good), `"mode"`, `"extra":0,"mode"`, 1), strings.Replace(string(good), `"hue":0,`, ``, 1),
		strings.Replace(string(good), `"night"`, `"noon"`, 1), string(good) + strings.Repeat(" ", lookLimit),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if l := loadLook(path); l != nil {
			t.Errorf("%.60q: %+v", bad, l)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != bad {
			t.Fatal("touched", err)
		}
	}
}

func TestHowTheWindowOpens(t *testing.T) {
	noon := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	midnight := noon.Add(12 * time.Hour)
	var none *Look
	if got := none.address(lang.ZH); got != "/desktop.html" {
		t.Error(got)
	}
	if got := none.address(lang.EN); got != "/desktop.html?lang=en" {
		t.Error(got)
	}
	if mine := chosen(); mine.panelAddress(lang.EN) != "/flyout.html?look=sky.222-100.160-80&lang=en" {
		t.Error(mine.panelAddress(lang.EN))
	}
	l := chosen()
	if got := l.address(lang.ZH); got != "/desktop.html?look=sky.222-100.160-80" {
		t.Error(got)
	}
	l.Mode = "dusk"
	if got := l.address(lang.ZH); got != "/desktop.html?look=dusk.222-100.160-80" {
		t.Error(got)
	}
	for _, c := range []struct {
		mode             string // empty: nothing chosen
		at               time.Time
		system, dark     bool
		red, green, blue uint8
	}{
		{"", noon, true, false, 0xcd, 0xe8, 0xf8},
		{"", midnight, false, true, 0x1b, 0x27, 0x4e},
		{"sky", noon, true, false, 0xa1, 0xb2, 0xc3},
		{"sky", midnight, false, true, 1, 2, 3},
		{"system", noon, true, true, 1, 2, 3},
		{"system", midnight, false, false, 0xa1, 0xb2, 0xc3},
		{"day", midnight, true, false, 0xa1, 0xb2, 0xc3},
		{"night", noon, false, true, 1, 2, 3},
		{"dusk", noon, true, false, 0xa1, 0xb2, 0xc3},
		{"dusk", midnight, true, false, 0xa1, 0xb2, 0xc3},
	} {
		var look *Look
		if c.mode != "" {
			l := chosen()
			l.Mode, look = c.mode, &l
		}
		dark := look.opensDark(c.at, func() bool { return c.system })
		if r, g, b := look.pane(dark); dark != c.dark || r != c.red || g != c.green || b != c.blue {
			t.Errorf("%+v: %v %02x%02x%02x", c, dark, r, g, b)
		}
	}
}
