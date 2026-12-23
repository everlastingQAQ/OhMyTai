//go:build !windows

package rest

func trimWorkingSet() {}

// PrivateWorkingSet is only queried on Windows; other platforms degrade safely.
func PrivateWorkingSet() (uint64, bool) { return 0, false }
