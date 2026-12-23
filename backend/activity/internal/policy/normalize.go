package policy

import (
	"strings"
	"time"

	"ohmytai/backend/activity/internal/span"
)

// Input describes [Start, End) at whole-second precision. App selects a known
// name in the catalog. Domain is an optional hostname, never a URL.
type Input struct {
	Start, End  time.Time
	App, Domain string
	State       State
}

type State uint8

const (
	Unknown State = iota
	Active
	Idle
	ForegroundVideo
	BackgroundAudio
	UnattendedAI
	Locked
	Sleeping
	Paused
)

// NormalizeBatch never exposes a partially validated batch.
func (c Catalog) NormalizeBatch(in []Input) ([]span.Span, error) {
	out := make([]span.Span, len(in))
	for i, e := range in {
		v, err := c.normalize(e)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func validInterval(start, end time.Time) bool {
	// Strip monotonic readings and use Sub's saturation for extreme times.
	duration := end.UTC().Sub(start.UTC())
	return !start.IsZero() && !end.IsZero() && start.Nanosecond() == 0 && end.Nanosecond() == 0 &&
		duration > 0 && duration <= span.MaxEvent && end.Unix() > start.Unix()
}

// normalize validates the interval before consulting any identifying fields.
func (c Catalog) normalize(e Input) (span.Span, error) {
	if !validInterval(e.Start, e.End) {
		return span.Span{}, span.ErrInvalid
	}
	r := span.Range{Start: e.Start.Unix(), End: e.End.Unix()}
	var kind span.Kind
	switch e.State {
	case Unknown:
		return span.Stopped(r, span.Unknown)
	case Locked:
		return span.Stopped(r, span.Locked)
	case Sleeping:
		return span.Stopped(r, span.Sleeping)
	case Paused:
		return span.Stopped(r, span.Paused)
	case BackgroundAudio, UnattendedAI:
		return span.Background(r)
	case Active:
		kind = span.Active
	case Idle:
		kind = span.Idle
	case ForegroundVideo:
		kind = span.Video
	default:
		return span.Span{}, span.ErrInvalid
	}
	id, rule, err := c.resolve(e.App, e.Domain)
	if err != nil {
		return span.Span{}, err
	}
	if rule.Policy == Exclude {
		return span.Stopped(r, span.Excluded)
	}
	if rule.Policy == InputOnly && kind != span.Active {
		return span.Background(r)
	}
	return span.Foreground(r, kind, id)
}

func (c Catalog) resolve(name, hostName string) (span.Identity, Rule, error) {
	app := c.apps[strings.ToLower(name)]
	rule := app.rule
	if rule.Policy == Exclude {
		return span.Identity{}, rule, nil
	}
	domain, ok := span.Hostname(hostName)
	if !ok {
		return span.Identity{}, Rule{}, span.ErrInvalid
	}
	// A subdomain must never reopen a privately excluded parent.
	for host := domain; host != ""; {
		if c.domains[host].Policy == Exclude {
			return span.Identity{}, Rule{Policy: Exclude}, nil
		}
		_, host, _ = strings.Cut(host, ".")
	}
	if app.name == "" {
		return span.Identity{}, Rule{}, span.ErrInvalid
	}
	site := c.domains[domain]
	if site.Policy != Inherit {
		rule.Policy = site.Policy
	}
	if site.Category != "" {
		rule.Category = site.Category
	}
	if rule.Policy == Inherit {
		rule.Policy = Standard
	}
	if rule.Category == "" {
		rule.Category = span.Other
	}
	return span.Identity{App: app.name, Domain: domain, Category: rule.Category}, rule, nil
}
