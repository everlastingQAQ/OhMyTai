package appid

import (
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/lang"
)

// A name made up here is kept in the settings and shown by the page, which
// takes it only when the store would.
func TestNamesMadeUpOnFirstUsePassTheNameRule(t *testing.T) {
	check := func(name string) {
		t.Helper()
		s, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{name: {}}})
		if err != nil {
			t.Errorf("%q is not a name an app may have", name)
			return
		}
		s.Close()
	}
	for _, l := range []lang.Lang{lang.ZH, lang.EN} {
		for exe := range common {
			name, _ := Suggest(exe, l)
			check(name)
		}
		name, _ := Suggest("----.exe", l)
		check(name)
		name, _ = Suggest("!!!.exe", l)
		check(name)
		check(SuggestChoice(Package("Example_Family!Photo", ""), "", l).Name)
	}
}
