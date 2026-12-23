package rest

import (
	"sync"
	_ "unsafe" // for linkname

	"modernc.org/memory"
)

// SQLite is translated C and allocates through modernc.org/libc, which keeps
// freed regions, up to the most it ever held, and offers no way to trim them.
//
// Verified against modernc.org/libc@v1.80.1 (libc.go:52: allocMu; mem.go:21:
// allocator) and modernc.org/memory@v1.12.1. Do not bump those modules blindly:
// Go does not verify //go:linkname variable names at compile time, so a Linux
// cross-build will still pass if Windows symbols are renamed. Always run
// `go test -count=1 ./internal/rest` natively on Windows after any upgrade.
//
//go:linkname allocator modernc.org/libc.allocator
var allocator memory.Allocator

//go:linkname allocatorMu modernc.org/libc.allocMu
var allocatorMu sync.Mutex
