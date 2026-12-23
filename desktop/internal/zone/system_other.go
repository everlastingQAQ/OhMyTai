//go:build !windows

package zone

import "time"

// System on non-Windows development hosts is the process Location.
func System() (string, *time.Location, error) { return time.Local.String(), time.Local, nil }

// keep the generated table referenced on every platform (tests use it)
var _ = windowsZones
