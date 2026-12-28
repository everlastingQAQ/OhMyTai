package supervisor

import (
	"strings"
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/lang"
)

// allowedName reports whether the store would take name as an app's.
func allowedName(t *testing.T, name string) bool {
	t.Helper()
	s, err := activity.Open(":memory:", activity.Rules{Apps: map[string]activity.Rule{name: {}}})
	if err != nil {
		return false
	}
	s.Close()
	return true
}

// The page takes a name of an app only when the store would (APP_NAME in
// data/contract.ts is the same rule), and refuses the whole day for one it
// does not. So what is made up here, in either language, must pass it.
func TestNamesMadeUpForThePagePassTheNameRule(t *testing.T) {
	if allowedName(t, "Editor (old)") || !allowedName(t, "Editor") {
		t.Fatal("the rule is not being asked")
	}
	orphaned := "OMT-" + appid.Package("Example_Family!Photo", "").ID
	full := strings.Repeat("e", nameBytes)
	for _, l := range []lang.Lang{lang.ZH, lang.EN} {
		r := &registry{
			labels:   map[string]string{"OMT-a": "Editor", "OMT-b": "Editor" + oldSuffix.In(l), "OMT-c": strings.ToUpper(full)},
			language: func() lang.Lang { return l },
		}
		var targets []activity.Target
		for _, name := range []string{"editor", orphaned, full} {
			targets = append(targets, activity.Target{Kind: "app", Name: name})
		}
		got := r.names(targets)
		if len(got) != len(targets) {
			t.Fatalf("%v: names = %q", l, got)
		}
		for _, name := range got {
			if !allowedName(t, name) {
				t.Errorf("%v: %q is not a name the page takes", l, name)
			}
		}
	}
}
