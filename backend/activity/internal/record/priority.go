// Package record resolves overlapping observations and plans atomic writes.
package record

import (
	"cmp"

	"ohmytai/backend/activity/internal/span"
)

// Ordering is semantic. Neither disk codes nor delivery order break ties.
func priority(v span.Span) int {
	switch v.Kind() {
	case span.Stop:
		switch v.Cause() {
		case span.Paused:
			return 10
		case span.Excluded:
			return 9
		case span.Sleeping:
			return 8
		case span.Locked:
			return 7
		case span.Unknown:
			return 6
		case span.LegacyStop:
			return 5
		}
	case span.Active:
		return 4
	case span.Video:
		return 3
	case span.Idle:
		return 2
	case span.Silent:
		return 1
	}
	return 0
}

// Higher-priority observations sort first. Only use properties preserved by clipping.
func compare(a, b span.Span) int {
	if c := cmp.Compare(priority(b), priority(a)); c != 0 {
		return c
	}
	x, y := a.Identity(), b.Identity()
	// The app first: which app a second is must not depend on whether a site
	// of it is known. Within one app, an observation with a site wins.
	if c := cmp.Compare(x.App, y.App); c != 0 {
		return c
	}
	if (x.Domain == "") != (y.Domain == "") {
		return cmp.Compare(len(y.Domain), len(x.Domain))
	}
	return cmp.Or(cmp.Compare(x.Domain, y.Domain), cmp.Compare(x.Category, y.Category))
}
