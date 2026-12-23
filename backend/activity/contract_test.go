package activity_test

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	a "ohmytai/backend/activity"
)

// Keep the boundary usable from outside activity, including variadic writes.
var _ func(string, a.Rules) (*a.Store, error) = a.Open
var _ interface {
	Record(context.Context, ...a.Event) error
	Day(context.Context, time.Time, a.View) (a.Report, error)
	DayDetails(context.Context, time.Time) ([]a.Detail, error)
	Close() error
} = (*a.Store)(nil)

func TestPublicTypesAndCodes(t *testing.T) {
	for _, v := range []any{
		a.Store{}, a.Rules{}, a.Rule{}, a.Event{}, a.State(0), a.Policy(0), a.Category(""),
		a.Reason(0), a.Detail{}, a.View(0), a.Report{}, a.Interval{}, a.Target{}, a.Usage{},
	} {
		if got := reflect.TypeOf(v).PkgPath(); got != "ohmytai/backend/activity" {
			t.Fatalf("%T has package path %q", v, got)
		}
	}
	if a.MaxEvent != 24*time.Hour || a.IdleLimit != 5*time.Minute || a.Unified != 0 || a.AppsOnly != 1 {
		t.Fatal("public timing or view constants changed")
	}
	for i, state := range []a.State{a.Unknown, a.Active, a.Idle, a.ForegroundVideo, a.BackgroundAudio, a.UnattendedAI, a.Locked, a.Sleeping, a.Paused} {
		if int(state) != i {
			t.Fatalf("state %d has value %d", i, state)
		}
	}
	for i, policy := range []a.Policy{a.Inherit, a.Standard, a.InputOnly, a.Exclude} {
		if int(policy) != i {
			t.Fatalf("policy %d has value %d", i, policy)
		}
	}
	if a.Other != "other" || a.Work != "work" || a.Study != "study" || a.Communication != "communication" || a.Entertainment != "entertainment" {
		t.Fatal("public category changed")
	}
	for i, reason := range []a.Reason{
		a.ReasonLegacyStop, a.ReasonUnknown, a.ReasonLocked, a.ReasonSleeping, a.ReasonExcluded, a.ReasonPaused,
		a.ReasonActive, a.ReasonVideo, a.ReasonShortIdle, a.ReasonDeductedIdle, a.ReasonBackground, a.ReasonUnobserved,
	} {
		if int(reason) != i || reason.Counted() != (i >= 6 && i <= 8) {
			t.Fatalf("unexpected reason %d at %d", reason, i)
		}
	}
	for code := range 256 {
		if a.Reason(code).Counted() != (code >= 6 && code <= 8) {
			t.Fatalf("unexpected counting rule for reason %d", code)
		}
	}
}

func TestPublicCodeRanges(t *testing.T) {
	ctx := t.Context()
	s, err := a.Open(":memory:", a.Rules{Apps: map[string]a.Rule{"Editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for code := range 256 {
		var policyErr, eventErr, viewErr error
		if code > 3 {
			policyErr = a.ErrRules
		}
		if code > 8 {
			eventErr = a.ErrEvent
		}
		if code > 1 {
			viewErr = a.ErrView
		}
		db, err := a.Open(":memory:", a.Rules{Apps: map[string]a.Rule{"Editor": {Policy: a.Policy(code)}}})
		if db != nil {
			db.Close()
		}
		if err != policyErr {
			t.Errorf("policy %d: %v", code, err)
		}
		start := time.Unix(int64(code), 0).UTC()
		e := a.Event{Start: start, End: start.Add(time.Second), State: a.State(code), App: "Editor"}
		if err := s.Record(ctx, e); err != eventErr {
			t.Errorf("state %d: %v", code, err)
		}
		if _, err := s.Day(ctx, start, a.View(code)); err != viewErr {
			t.Errorf("view %d: %v", code, err)
		}
	}
}

func TestPublicEmptyDayAndErrorPrecedence(t *testing.T) {
	if _, err := a.Open("", a.Rules{Apps: map[string]a.Rule{"": {}}}); err != a.ErrRules {
		t.Fatalf("bad rules must fail before path checking, got %v", err)
	}
	s, err := a.Open(":memory:", a.Rules{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	d := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	day, err := s.Day(ctx, d, a.Unified)
	want := a.Report{Date: "2026-12-01", CategorySeconds: map[a.Category]int64{}, Timeline: []a.Interval{}, Ranking: []a.Usage{}}
	if err != nil || !reflect.DeepEqual(day, want) {
		t.Fatalf("empty report = %#v, %v", day, err)
	}
	details, err := s.DayDetails(ctx, d)
	if err != nil || !reflect.DeepEqual(details, []a.Detail{{Start: d, End: d.Add(24 * time.Hour), Reason: a.ReasonUnobserved}}) {
		t.Fatalf("empty details = %#v, %v", details, err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Record(canceled, a.Event{}); err != a.ErrEvent {
		t.Fatalf("event before cancellation: %v", err)
	}
	if err := s.Record(canceled); err != context.Canceled {
		t.Fatalf("empty write: %v", err)
	}
	if _, err := s.Day(canceled, d, a.View(255)); err != a.ErrView {
		t.Fatalf("view before cancellation: %v", err)
	}
	if r, err := s.Day(canceled, d, a.Unified); err != context.Canceled || !reflect.DeepEqual(r, a.Report{}) {
		t.Fatalf("canceled read: %#v, %v", r, err)
	}
	expired, stop := context.WithDeadline(ctx, time.Time{})
	defer stop()
	if v, err := s.DayDetails(expired, d); err != context.DeadlineExceeded || v != nil {
		t.Fatalf("expired details: %#v, %v", v, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx); err != a.ErrStorage {
		t.Fatalf("closed write: %v", err)
	}
}

func TestPublicNonemptyDayAndOwnership(t *testing.T) {
	ctx := t.Context()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	end := start.Add(75 * time.Second)
	want := a.Report{
		Date: "2026-12-01", TotalSeconds: 75, HourlySeconds: [24]int64{75},
		CategorySeconds: map[a.Category]int64{a.Study: 75},
		Timeline:        []a.Interval{{Start: start, End: end, App: "Browser", Domain: "learn.example", Category: a.Study}},
		Ranking:         []a.Usage{{Target: a.Target{Kind: "site", Name: "learn.example"}, Seconds: 75}},
	}
	for _, muted := range []bool{true, false} {
		s, err := a.Open(":memory:", a.Rules{Apps: map[string]a.Rule{"Browser": {Category: a.Study}}})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		events := []a.Event{
			{Start: start, End: end, App: "browser", Domain: "LEARN.example.", State: a.ForegroundVideo, Muted: muted},
			{Start: end, End: end.Add(time.Second), State: a.Locked},
		}
		original := slices.Clone(events)
		if err := s.Record(ctx, events...); err != nil || !slices.Equal(events, original) {
			t.Fatalf("write failed or modified inputs: %v", err)
		}
		for range 2 {
			got, err := s.Day(ctx, start, a.Unified)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("report: %#v, %v", got, err)
			}
			got.Timeline[0].App = ""
			got.Ranking[0].Name = ""
			clear(got.CategorySeconds)
			d, err := s.DayDetails(ctx, start)
			if err != nil || !slices.Equal(d, []a.Detail{
				{Start: start, End: end, Reason: a.ReasonVideo},
				{Start: end, End: events[1].End, Reason: a.ReasonLocked},
				{Start: events[1].End, End: start.AddDate(0, 0, 1), Reason: a.ReasonUnobserved},
			}) {
				t.Fatalf("details: %#v, %v", d, err)
			}
			d[0].Reason = a.ReasonPaused
		}
	}
}
