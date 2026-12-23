package rest

import (
	"sync"
	_ "unsafe" // for linkname

	"modernc.org/memory"
)

// SQLite is translated C and allocates through modernc.org/libc, which keeps
// freed regions, up to the most it ever held, and offers no way to trim them.
//
// Verified against modernc.org/libc@v1.80.1 (libc_musl.go:151-152: allocator,
// allocatorMu) and modernc.org/memory@v1.12.1. Do not bump those modules
// blindly; re-run `go test -count=1 ./internal/rest` on Linux (and on Windows
// for sqlite_windows.go) because //go:linkname variable names are not checked
// at compile time.
//
//go:linkname allocator modernc.org/libc.allocator
var allocator memory.Allocator

//go:linkname allocatorMu modernc.org/libc.allocatorMu
var allocatorMu sync.Mutex
