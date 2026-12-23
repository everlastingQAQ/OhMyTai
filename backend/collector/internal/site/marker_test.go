package site

import (
	"testing"

	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

func TestOnlyVerifiedOrdinaryReadsAddress(t *testing.T) {
	profile := &native.Profile{Normal: []native.Step{{ID: "normal"}}, Private: []native.Step{{ID: "private"}}}
	for _, tc := range []struct {
		name                              string
		profile                           *native.Profile
		private, normal, failed, disabled bool
		want                              int
	}{
		{name: "no layout"},
		{name: "private", profile: profile, private: true},
		{name: "both", profile: profile, private: true, normal: true},
		{name: "no evidence", profile: profile},
		{name: "conversion failure", profile: profile, normal: true, failed: true},
		{name: "disabled", profile: profile, normal: true, disabled: true},
		{name: "ordinary", profile: profile, normal: true, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mode(tc.profile, func(path []native.Step) (bool, bool) {
				if path[0].ID == "private" {
					return tc.private, !tc.failed
				}
				return tc.normal, true
			})
			reads := 0
			v := inspect(m, !tc.disabled, func() native.Site { reads++; return native.Site{Mode: observe.Ordinary, Domain: "test.example"} })
			if reads != tc.want || (v.Domain != "") != (tc.want == 1) {
				t.Fatal("unexpected address access")
			}
		})
	}
}
func TestMalformedBSTRIsNotAbsence(t *testing.T) {
	for _, actual := range [][]uint16{{1, 0}, {0xd800}, {0xdc00}, {0xdbff, 1}} {
		if _, ok := compareMarker(actual, []uint16{1}); ok {
			t.Fatal("invalid marker accepted")
		}
	}
	valid := []uint16{0xd800, 0xdc00}
	if same, ok := compareMarker(valid, valid); !ok || !same {
		t.Fatal("valid surrogate pair rejected")
	}
}
