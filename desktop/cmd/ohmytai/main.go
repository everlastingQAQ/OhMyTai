// Command ohmytai is the single Windows GUI exe with three entries:
// no arguments (activate or become the background and open the window),
// --background (login start) and --ui (the window, started by the
// background). Only this package links both Wails and the backend.
package main

import (
	"os"

	"ohmytai/desktop/internal/bg"
	"ohmytai/desktop/internal/launch"
	"ohmytai/desktop/internal/ui"
	"ohmytai/desktop/internal/winutil"
)

func main() {
	code := launch.Dispatch(os.Args[1:], launch.Modes{
		Precheck:  launch.Precheck,
		Settle:    settle,
		CleanHome: launch.CleanHome,
		Elect:     launch.Elect,
		// The main thread must keep answering window messages in every
		// mode, see winutil.Pump. ui.Run hands it to Wails.
		Background: func(fromUser bool) (code int) {
			winutil.Pump(func() { code = bg.Run(bg.Options{Build: launch.Build, FromUser: fromUser, Settled: launch.Settled}) })
			return
		},
		UI: func() int {
			return ui.Run(ui.Options{Build: launch.Build, Activate: func() int { c, _ := activate(); return c }})
		},
		IconHelper: func() (code int) {
			winutil.Pump(func() { code = bg.RunIconHelper() })
			return
		},
		Activate: activate,
	})
	if code == launch.ExitUsage {
		winutil.MessageBox("OhMyTai", "用法：OhMyTai.exe [--background]", winutil.MBOK|winutil.MBIconInfo)
	}
	os.Exit(code)
}

func settle() (done bool, code int) {
	winutil.Pump(func() { done, code = launch.Settle() })
	return
}

func activate() (code int, again bool) {
	winutil.Pump(func() { code, again = launch.Activate() })
	return
}
