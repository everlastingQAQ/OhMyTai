package site

import (
	"slices"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

// A failed marker lookup cannot establish absence. Private wins even when a
// provider exposes both markers during a transition.
func mode(profile *native.Profile, lookup func([]native.Step) (present, ok bool)) observe.Mode {
	if profile == nil {
		return observe.Unverified
	}
	private, ok := lookup(profile.Private)
	if !ok {
		return observe.Unverified
	}
	if private {
		return observe.Private
	}
	if ordinary, ok := lookup(profile.Normal); ok && ordinary {
		return observe.Ordinary
	}
	return observe.Unverified
}

// The closure contains all document traversal, including reading the value.
func inspect(m observe.Mode, enabled bool, document func() native.Site) native.Site {
	if m != observe.Ordinary || !enabled {
		return native.Site{Mode: m}
	}
	return document()
}

// UIA BSTRs are length-prefixed. Reject embedded NULs and unpaired surrogates
// even when a length mismatch would otherwise hide the conversion failure.
func compareMarker(actual, expected []uint16) (bool, bool) {
	for i := 0; i < len(actual); i++ {
		unit := actual[i]
		switch {
		case unit == 0:
			return false, false
		case unit >= 0xd800 && unit <= 0xdbff:
			i++
			if i >= len(actual) || actual[i] < 0xdc00 || actual[i] > 0xdfff {
				return false, false
			}
		case unit >= 0xdc00 && unit <= 0xdfff:
			return false, false
		}
	}
	return slices.Equal(actual, expected), true
}
