//go:build windows || linux

package rest

func trimSQLite() {
	allocatorMu.Lock()
	defer allocatorMu.Unlock()
	_ = allocator.Trim() // a region that cannot be released stays for reuse
}
