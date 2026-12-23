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
	"./internal/webview2", "./internal/winutil", "./internal/rest"}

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
		"ohmytai/desktop/internal/bg", "ohmytai/desktop/internal/supervisor", "ohmytai/desktop/internal/hostapi"}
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
