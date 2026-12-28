package internal_test

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// goList runs go list for GOOS=windows GOARCH=amd64 CGO_ENABLED=0.
func goList(t *testing.T, args ...string) []string {
	t.Helper()
	cmd := exec.Command("go", append([]string{"list"}, args...)...)
	cmd.Dir = ".."
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list %v: %v\n%s", args, err, out)
	}
	return strings.Fields(string(out))
}

var background = []string{"./internal/bg", "./internal/supervisor", "./internal/hostapi", "./internal/ipc", "./internal/tray",
	"./internal/uiproc", "./internal/launch", "./internal/zone", "./internal/settings", "./internal/paths", "./internal/instance",
	"./internal/webview2", "./internal/winutil", "./internal/rest",
	"./internal/dataops", "./internal/backup", "./internal/swap", "./internal/csvexport", "./internal/recovery", "./internal/outfile",
	"./internal/durable", "./internal/keep", "./internal/websites", "./internal/sitelink", "./internal/browsersetup", "./internal/browserwire",
	"./internal/siteicons",
	"./internal/pause", "./internal/flyout", "./internal/correctionfile", "./internal/programs", "./internal/suggestfile", "./internal/lang", "./internal/langfile"}

// T-D1: no background package links Wails.
func TestBackgroundHasNoWails(t *testing.T) {
	for _, p := range background {
		for _, d := range goList(t, "-deps", p) {
			if strings.HasPrefix(d, "github.com/wailsapp/") {
				t.Errorf("%s depends on %s", p, d)
			}
		}
	}
}

// T-D2: the window process links neither the store, the collector,
// SQLite nor the background packages.
func TestUIHasNoStore(t *testing.T) {
	deps := goList(t, "-deps", "./internal/ui")
	bad := []string{"ohmytai/backend/activity", "ohmytai/backend/collector", "modernc.org/sqlite",
		"ohmytai/desktop/internal/bg", "ohmytai/desktop/internal/supervisor", "ohmytai/desktop/internal/hostapi",
		"ohmytai/desktop/internal/websites", "ohmytai/desktop/internal/sitelink", "ohmytai/desktop/internal/browsersetup"}
	for _, d := range deps {
		for _, b := range bad {
			if d == b || strings.HasPrefix(d, b+"/") {
				t.Errorf("ui depends on %s", d)
			}
		}
	}
	if !slices.Contains(deps, "github.com/wailsapp/wails/v3/pkg/application") {
		t.Fatal("ui does not link Wails")
	}
}

// T-D3: only cmd/ohmytai has both Wails and the store, and it imports
// exactly launch, bg, ui and winutil (plus os).
func TestOnlyMainJoins(t *testing.T) {
	for _, p := range goList(t, "./...") {
		deps := goList(t, "-deps", p)
		wails := slices.ContainsFunc(deps, func(d string) bool { return strings.HasPrefix(d, "github.com/wailsapp/") })
		store := slices.Contains(deps, "ohmytai/backend/activity")
		if wails && store && p != "ohmytai/desktop/cmd/ohmytai" {
			t.Errorf("%s links both Wails and the store", p)
		}
	}
	imports := goList(t, "-f", `{{join .Imports " "}}`, "./cmd/ohmytai")
	want := []string{"ohmytai/desktop/internal/bg", "ohmytai/desktop/internal/launch", "ohmytai/desktop/internal/ui", "ohmytai/desktop/internal/winutil", "os"}
	slices.Sort(imports)
	if !slices.Equal(imports, want) {
		t.Fatalf("cmd/ohmytai imports %v", imports)
	}
}

// The packages that know the data formats and file handling stand on their
// own: none knows the window, the tray or how recording is run.
func TestDataPackagesAreIndependent(t *testing.T) {
	bad := []string{"ohmytai/desktop/internal/bg", "ohmytai/desktop/internal/supervisor", "ohmytai/desktop/internal/hostapi",
		"ohmytai/desktop/internal/tray", "ohmytai/desktop/internal/ui", "ohmytai/desktop/internal/uiproc", "ohmytai/desktop/internal/ipc"}
	for _, p := range []string{"./internal/dataops", "./internal/backup", "./internal/swap", "./internal/csvexport", "./internal/recovery", "./internal/outfile",
		"./internal/durable", "./internal/keep", "./internal/correctionfile"} {
		for _, d := range goList(t, "-deps", p) {
			if slices.Contains(bad, d) {
				t.Errorf("%s depends on %s", p, d)
			}
		}
	}
	// The file replacement holds no knowledge of what the files are: all it
	// uses of ours is the durable rename.
	for _, d := range goList(t, "-deps", "./internal/swap") {
		if strings.HasPrefix(d, "ohmytai/") && d != "ohmytai/desktop/internal/swap" && d != "ohmytai/desktop/internal/durable" {
			t.Errorf("swap depends on %s", d)
		}
	}
}

// The helper a browser starts is a small program of its own: no store, no
// collector, no SQLite, no window. Each part of the websites knows only what
// it says to its neighbour.
func TestWebsitePartsKnowOnlyTheirNeighbours(t *testing.T) {
	for p, may := range map[string][]string{
		"./cmd/browserhost":       {"cmd/browserhost", "internal/browserhost", "internal/browserwire", "internal/ipc", "internal/winutil"},
		"./internal/browserwire":  {"internal/browserwire"},
		"./internal/browserhost":  {"internal/browserhost", "internal/browserwire"},
		"./internal/sitelink":     {"internal/sitelink", "internal/browserwire"},
		"./internal/websites":     {"internal/websites", "internal/browserwire", "internal/settings", "internal/strictjson"},
		"./internal/browsersetup": {"internal/browsersetup", "internal/browserwire", "internal/settings", "internal/strictjson"},
	} {
		for _, d := range goList(t, "-deps", p) {
			if strings.HasPrefix(d, "github.com/wailsapp/") || strings.HasPrefix(d, "modernc.org/") {
				t.Errorf("%s depends on %s", p, d)
			}
			// What the settings file itself needs of the backend is its own affair.
			ours, ok := strings.CutPrefix(d, "ohmytai/desktop/")
			if ok && !slices.Contains(may, ours) && !(slices.Contains(may, "internal/settings") && slices.Contains(goList(t, "-deps", "./internal/settings"), d)) {
				t.Errorf("%s depends on %s", p, d)
			}
			if strings.HasPrefix(d, "ohmytai/backend/") && !slices.Contains(may, "internal/settings") {
				t.Errorf("%s depends on %s", p, d)
			}
		}
	}
}

// What every package words itself with knows nothing at all: lang has no
// file, no system and no package of ours behind it.
// The pause knows a clock and a zone, the panel's rules know neither the
// system nor the program: each can be read and tested by itself.
func TestPauseAndPanelRulesStandAlone(t *testing.T) {
	zoneDeps := goList(t, "-deps", "./internal/zone")
	for p, may := range map[string][]string{
		"./internal/pause":  {"internal/pause", "internal/zone", "internal/strictjson", "internal/lang"},
		"./internal/flyout": {"internal/flyout"},
		"./internal/lang":   {"internal/lang"},
		"./internal/tray":   {"internal/tray", "internal/winutil", "internal/lang"},
		"./internal/uiproc": {"internal/uiproc"},
	} {
		for _, d := range goList(t, "-deps", p) {
			// What the zone needs of the backend is its own affair.
			if slices.Contains(may, "internal/zone") && slices.Contains(zoneDeps, d) {
				continue
			}
			if ours, ok := strings.CutPrefix(d, "ohmytai/desktop/"); ok && !slices.Contains(may, ours) {
				t.Errorf("%s depends on %s", p, d)
			}
			if strings.HasPrefix(d, "ohmytai/backend/") {
				t.Errorf("%s depends on %s", p, d)
			}
		}
	}
}

// The rules of correcting time know neither files, nor the settings, nor the
// page; the file that keeps them knows nothing of how they are used.
func TestCorrectionsStandAlone(t *testing.T) {
	rules := []string{"ohmytai/backend/activity/correction", "ohmytai/backend/activity/internal/span"}
	for _, d := range goList(t, "-deps", rules[0]) {
		if d == "os" || d == "encoding/json" || strings.HasPrefix(d, "ohmytai/") && !slices.Contains(rules, d) {
			t.Errorf("correction depends on %s", d)
		}
	}
	settingsDeps := goList(t, "-deps", "./internal/settings")
	for _, d := range goList(t, "-deps", "./internal/correctionfile") {
		if strings.HasPrefix(d, "ohmytai/") && !slices.Contains(settingsDeps, d) && !slices.Contains(rules, d) &&
			d != "ohmytai/desktop/internal/correctionfile" && d != "ohmytai/desktop/internal/strictjson" {
			t.Errorf("correctionfile depends on %s", d)
		}
	}
}

// The table of programs knows neither settings nor files, and what keeps the
// list of the offers turned down knows nothing of the table or of who asks.
func TestSuggestionPartsStandAlone(t *testing.T) {
	for p, may := range map[string][]string{
		"./internal/programs":    {"internal/programs"},
		"./internal/suggestfile": append(slices.Clone(ownDeps(t, "./internal/settings")), "internal/suggestfile", "internal/strictjson"),
	} {
		for _, d := range ownDeps(t, p) {
			if !slices.Contains(may, d) {
				t.Errorf("%s depends on %s", p, d)
			}
		}
	}
}

// ownDeps are the packages of this module that p is built from.
func ownDeps(t *testing.T, p string) []string {
	var out []string
	for _, d := range goList(t, "-deps", p) {
		if ours, ok := strings.CutPrefix(d, "ohmytai/desktop/"); ok {
			out = append(out, ours)
		}
	}
	return out
}
