package daily

import (
	"cmp"
	"errors"
	"slices"
)

type View uint8

const (
	Unified View = iota
	AppsOnly
)

func (v View) Valid() bool { return v == Unified || v == AppsOnly }

var ErrView = errors.New("invalid ranking view")

type Target struct {
	Kind string
	Name string
}
type Usage struct {
	Target
	Seconds int64
}

// TargetOf attributes a counted interval to one target in a valid view.
func TargetOf(app, domain string, view View) Target {
	if view == Unified && domain != "" {
		return Target{Kind: "site", Name: domain}
	}
	return Target{Kind: "app", Name: app}
}

// CompareTarget orders ties independently of whole-day usage.
func CompareTarget(a, b Target) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
}

func (s Snapshot) Ranking(view View) ([]Usage, error) {
	if !view.Valid() {
		return nil, ErrView
	}
	targets := make(map[Target]int64)
	for _, p := range s.parts {
		if !p.reason.Counted() {
			continue
		}
		target := TargetOf(p.id.App, p.id.Domain, view)
		targets[target] += p.End - p.Start
	}
	out := make([]Usage, 0, len(targets))
	for target, n := range targets {
		out = append(out, Usage{Target: target, Seconds: n})
	}
	slices.SortFunc(out, func(a, b Usage) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), CompareTarget(a.Target, b.Target))
	})
	return out, nil
}
