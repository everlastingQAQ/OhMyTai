// Command browserhost is the helper the browser starts for the OhMyTai
// extension (Native Messaging). It is a program of its own, not OhMyTai.exe:
// it lives as long as the browser, and must not hold that file open or weigh
// much. It links neither the store, the collector, SQLite nor Wails.
package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"

	"ohmytai/desktop/internal/browserhost"
	"ohmytai/desktop/internal/browserwire"
)

func main() {
	// The browser names the extension that asked for the helper. Only ours
	// is served; the registration says so too.
	if len(os.Args) < 2 || os.Args[1] != browserwire.Origin {
		os.Exit(1)
	}
	exe, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	dir := filepath.Dir(exe)
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(20)
	debug.SetMemoryLimit(8 << 20)
	relay := browserhost.Relay{In: os.Stdin, Out: os.Stdout,
		Dial: func() (io.ReadWriteCloser, error) { return dial(filepath.Join(dir, browserwire.Sidecar)) }}
	if relay.Run() != nil {
		os.Exit(1)
	}
}
