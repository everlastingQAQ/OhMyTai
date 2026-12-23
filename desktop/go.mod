module ohmytai/desktop

go 1.26.0

require (
	github.com/tc-hib/winres v0.3.1
	github.com/wailsapp/wails/v3 v3.1.0
	golang.org/x/sys v0.49.0
	// Pinned: internal/rest uses //go:linkname into modernc.org/libc@v1.80.1
	// (allocator + allocatorMu in libc_musl.go:151-152 on Linux; allocMu in
	// libc.go:52 and allocator in mem.go:21 on Windows) and
	// modernc.org/memory@v1.12.1. Do not bump without verifying those symbols
	// and running `go test -count=1 ./internal/rest` on both Linux and Windows.
	modernc.org/libc v1.80.1
	modernc.org/memory v1.12.1
	modernc.org/sqlite v1.64.0
	ohmytai/backend v0.0.0
)

require (
	github.com/coder/websocket v1.8.14 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/nfnt/resize v0.0.0-20180221191011-83c6a9932646 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/image v0.45.0 // indirect
	golang.org/x/term v0.46.0 // indirect
	modernc.org/mathutil v1.7.1 // indirect
)

replace ohmytai/backend => ../backend
