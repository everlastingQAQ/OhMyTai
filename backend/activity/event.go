// Package activity accounts for bounded foreground observations on one device.
package activity

import (
	"errors"
	"time"

	"ohmytai/backend/activity/internal/daily"
	"ohmytai/backend/activity/internal/policy"
	"ohmytai/backend/activity/internal/span"
)

// Event describes [Start, End) at whole-second precision. App selects a known
// name in Rules.Apps. Domain is an optional hostname, never a URL.
type Event struct {
	Start, End  time.Time
	App, Domain string
	State       State
	Muted       bool // Hearing the audio is irrelevant to confirmed foreground video.
}

type State uint8

const (
	Unknown         State = State(policy.Unknown)
	Active          State = State(policy.Active)
	Idle            State = State(policy.Idle)
	ForegroundVideo State = State(policy.ForegroundVideo)
	BackgroundAudio State = State(policy.BackgroundAudio)
	UnattendedAI    State = State(policy.UnattendedAI)
	Locked          State = State(policy.Locked)
	Sleeping        State = State(policy.Sleeping)
	Paused          State = State(policy.Paused)
)

const (
	IdleLimit = time.Duration(daily.DefaultIdle) * time.Second
	MaxEvent  = span.MaxEvent
)

// Rules is copied on Open. Apps is a catalog of trusted display names. Only
// catalog entries, never raw foreground window strings, can be stored as apps.
type Rules struct {
	Apps    map[string]Rule
	Domains map[string]Rule
}

type Rule struct {
	Policy   Policy
	Category Category
}

type Policy uint8

const (
	Inherit   Policy = Policy(policy.Inherit) // Use the app's policy, or Standard at the app level.
	Standard  Policy = Policy(policy.Standard)
	InputOnly Policy = Policy(policy.InputOnly)
	Exclude   Policy = Policy(policy.Exclude) // Wins over other foreground rules. Background input is always anonymous.
)

type Category string

const (
	Other         Category = Category(span.Other)
	Work          Category = Category(span.Work)
	Study         Category = Category(span.Study)
	Communication Category = Category(span.Communication)
	Entertainment Category = Category(span.Entertainment)
)

var (
	ErrRules = errors.New("activity: invalid or duplicate rule")
	ErrEvent = errors.New("activity: invalid interval, state, app or domain")
)

func internalRules(rules map[string]Rule) map[string]policy.Rule {
	out := make(map[string]policy.Rule, len(rules))
	for name, r := range rules {
		out[name] = policy.Rule{Policy: policy.Policy(r.Policy), Category: span.Category(r.Category)}
	}
	return out
}
