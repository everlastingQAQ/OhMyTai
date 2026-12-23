package supervisor

import (
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/settings"
)

// Synthetic microbenchmark of identity admission only. The end-to-end
// replay separately exercises the timeline, SQLite, IPC and browser.
func BenchmarkForegroundAdmission(b *testing.B) {
	for _, mode := range []string{settings.Automatic, settings.Selected} {
		b.Run(mode, func(b *testing.B) {
			config := authorizedScope()
			first := appid.Classic("Editor.exe", "Example", "Editor")
			second := appid.Classic("Chat.exe", "Example", "Chat")
			config.Mode = mode
			if mode == settings.Selected {
				for _, id := range []appid.Identity{first, second} {
					config.Apps = append(config.Apps, settings.App{Exe: id.Exe, Name: id.Exe, Category: "Work", Source: "user", Policy: "Standard"})
				}
			}
			reg := newRegistry(config, func(p appid.Process) (appid.Identity, appid.Locator) {
				if p.PID == 1 {
					return first, p.Locator
				}
				return second, p.Locator
			}, nil)
			cfg := reg.config(false)
			store, err := activity.Open(":memory:", rulesFor(config))
			if err != nil {
				b.Fatal(err)
			}
			defer store.Close()
			fg := [2]collector.Foreground{{Executable: first.Exe}, {Executable: second.Exe}}
			for i := range fg {
				fg[i].PID = uint32(1 + i)
				fg[i].Born = 100
				if key := cfg.Match(store, fg[i]); key != "" {
					reg.confirm(key)
				} else {
					b.Fatal("invalid source")
				}
			}
			b.ReportAllocs()
			var switchCount int
			for b.Loop() {
				switchCount++
				if cfg.Match(store, fg[switchCount%2]) == "" {
					b.Fatal("lost identity")
				}
			}
		})
	}
}
