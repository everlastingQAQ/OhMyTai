package activity_test

import (
	"testing"

	a "ohmytai/backend/activity"
)

func TestForegroundPolicy(t *testing.T) {
	rules := exampleRules()
	rules.Apps["No"] = a.Rule{Policy: a.Exclude}
	rules.Apps["AI"] = a.Rule{Policy: a.InputOnly}
	rules.Domains["child.block.example"] = a.Rule{Policy: a.Standard}
	s := openStore(t, ":memory:", rules)
	rules.Domains["block.example"] = a.Rule{Policy: a.Exclude}
	other := openStore(t, ":memory:", rules)
	rules.Domains["block.example"] = a.Rule{Policy: a.InputOnly}
	only := openStore(t, ":memory:", rules)
	clear(rules.Apps)
	clear(rules.Domains)
	for _, tc := range []struct {
		store       *a.Store
		app, domain string
		want        a.Policy
		restricted  bool
		err         error
	}{
		{s, "Editor", "", a.Standard, false, nil},
		{s, "NO", "invalid", a.Exclude, false, nil},
		{s, "AI", "", a.InputOnly, false, nil},
		{s, "ai", "child.block.example", a.Standard, false, nil},
		{other, "Editor", "", a.Standard, true, nil},
		{other, "Browser", "Child.Block.example.", a.Exclude, true, nil},
		{only, "Browser", "block.example", a.InputOnly, true, nil},
		{only, "Browser", "child.block.example", a.Standard, true, nil},
		{s, "Unknown", "", a.Inherit, true, a.ErrEvent},
		{s, "Editor", "invalid", a.Inherit, true, a.ErrEvent},
	} {
		if p, b, err := tc.store.ForegroundPolicy(tc.app, tc.domain); p != tc.want || b != tc.restricted || err != tc.err {
			t.Fatalf("unexpected policy %v %v %v", p, b, err)
		}
	}
}
