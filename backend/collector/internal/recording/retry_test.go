package recording

import (
	"context"
	"slices"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/timeline"
)

type faultStore struct {
	Handle
	answers      []activity.Attempt
	applied      bool
	verifyErrors []error
	openErrors   []error
	log          []string
	events       []activity.Event
}

func (f *faultStore) Record(ctx context.Context, events ...activity.Event) (activity.Attempt, error) {
	f.log = append(f.log, "write")
	if f.events == nil {
		f.events = slices.Clone(events)
	} else if !slices.Equal(f.events, events) {
		panic("batch changed")
	}
	if len(f.answers) == 0 {
		return activity.Attempt{Outcome: activity.Committed, Trusted: true}, nil
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	if a.Busy() {
		return a, activity.ErrBusy
	}
	if a.Code == 13 {
		return a, activity.ErrFull
	}
	return a, activity.ErrStorage
}
func (f *faultStore) Reconnect(context.Context) error {
	f.log = append(f.log, "reopen")
	if len(f.openErrors) == 0 {
		return nil
	}
	e := f.openErrors[0]
	f.openErrors = f.openErrors[1:]
	return e
}
func (f *faultStore) Applied(_ context.Context, events ...activity.Event) (bool, error) {
	if !slices.Equal(f.events, events) {
		panic("verification changed the batch")
	}
	f.log = append(f.log, "check")
	if len(f.verifyErrors) > 0 {
		e := f.verifyErrors[0]
		f.verifyErrors = f.verifyErrors[1:]
		return false, e
	}
	return f.applied, nil
}

type tracker struct {
	state, class string
	results      []activity.Outcome
}

func (*tracker) Begin() bool { return true }
func (t *tracker) Resolve(o activity.Outcome, _ string) bool {
	t.results = append(t.results, o)
	return true
}
func (t *tracker) Status(state, class string) { t.state = state; t.class = class }

func TestFrozenRetry(t *testing.T) {
	unknown := activity.Attempt{Outcome: activity.CommitUnknown}
	dirty := activity.Attempt{Outcome: activity.RollbackFailed}
	busy := activity.Attempt{Outcome: activity.RollbackFailed, Code: 5}
	clean := activity.Attempt{Outcome: activity.CleanRollback, Trusted: true}
	full := activity.Attempt{Outcome: activity.CleanRollback, Trusted: true, Code: 13}
	for _, tc := range []struct {
		name    string
		answers []activity.Attempt
		checks  []error
		applied bool
		ops     []string
		failure string
	}{
		{"verify busy", []activity.Attempt{unknown}, []error{activity.ErrBusy, activity.ErrBusy}, true, []string{"write", "reopen", "check", "check", "check"}, ""},
		{"verify connection lost", []activity.Attempt{unknown}, []error{activity.ErrStorage}, true, []string{"write", "reopen", "check", "reopen", "check"}, ""},
		{"not applied", []activity.Attempt{unknown}, nil, false, []string{"write", "reopen", "check", "write"}, ""},
		{"rollback", []activity.Attempt{dirty}, nil, false, []string{"write", "reopen", "write"}, ""},
		{"lock", []activity.Attempt{busy, busy, busy, busy}, nil, false, []string{"write", "reopen", "write", "reopen", "write", "reopen", "write", "reopen", "write"}, ""},
		{"limit", []activity.Attempt{dirty, dirty, dirty, dirty}, nil, false, []string{"write", "reopen", "write", "reopen", "write", "reopen", "write"}, "untrusted"},
		{"io", []activity.Attempt{clean, clean, clean, clean}, nil, false, []string{"write", "write", "write", "write", "reopen", "write"}, ""},
		{"full", []activity.Attempt{full, full, full, full}, nil, false, []string{"write", "write", "write", "write", "write"}, ""},
		{"fatal", []activity.Attempt{{Outcome: activity.CommitUnknown, Code: 11}}, nil, false, []string{"write"}, "permanent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			retry := make(chan struct{})
			close(retry)
			f := &faultStore{answers: tc.answers, applied: tc.applied, verifyErrors: tc.checks}
			owner := &tracker{}
			s := Saver{Handle: f, Owner: owner, Retry: retry}
			err := s.Save(t.Context(), Batch{{App: "Editor"}})
			if !slices.Equal(f.log, tc.ops) || tc.failure != "" && (err != ErrWrite || owner.class != tc.failure) || tc.failure == "" && (err != nil || owner.results[len(owner.results)-1] != activity.Committed) {
				t.Fatal(f.log, owner, err)
			}
		})
	}
}

func TestBoundedRetries(t *testing.T) {
	var d backoff
	var elapsed time.Duration
	n := 0
	for elapsed < time.Minute {
		n++
		elapsed += d.next(false)
	}
	if n > 20 || d.next(false) != 5*time.Second {
		t.Fatal(n)
	}
	if d.next(true) != time.Second {
		t.Fatal("wrong lock delay")
	}
	for range 8 {
		d.next(true)
	}
	if d.next(true) != 30*time.Second {
		t.Fatal("no lock cap")
	}
	now := time.Now()
	s := Saver{}
	if !s.allow(now) || !s.allow(now) || !s.allow(now) || s.allow(now) || !s.allow(now.Add(10*time.Minute)) {
		t.Fatal("recovery budget")
	}
}

type midnightRead struct{ calls int }

func (m *midnightRead) DayDetails(context.Context, time.Time) ([]activity.Detail, error) {
	m.calls++
	if m.calls == 2 || m.calls == 3 {
		return nil, activity.ErrBusy
	}
	return nil, nil
}
func TestAdmitDoesNotRepeatPriorDay(t *testing.T) {
	var b Batcher
	c := t.Context()
	r := new(midnightRead)
	last := timeline.Span{Start: 86399, End: 86400}
	next := timeline.Span{Start: 86400, End: 86401}
	if _, err := b.Admit(c, r, last); err != nil || !b.Before(next) {
		t.Fatal(err)
	}
	first := b.Freeze()
	for range 2 {
		if _, err := b.Admit(c, r, next); err != activity.ErrBusy || b.through.Unix() != 86400 || len(b.batch) != 0 {
			t.Fatal(err)
		}
	}
	if _, err := b.Admit(c, r, next); err != nil || len(first) != 1 || len(b.Freeze()) != 1 {
		t.Fatal(err)
	}
}

func TestReconnectContentionDoesNotConsumeAllowance(t *testing.T) {
	retry := make(chan struct{})
	close(retry)
	f := &faultStore{
		answers:    []activity.Attempt{{Outcome: activity.CommitUnknown}},
		openErrors: []error{activity.ErrBusy, activity.ErrBusy, activity.ErrBusy, activity.ErrBusy},
		applied:    true,
	}
	owner := new(tracker)
	s := Saver{Handle: f, Owner: owner, Retry: retry}
	if err := s.Save(t.Context(), Batch{{App: "Editor"}}); err != nil || len(s.recoveries) != 1 || !slices.Equal(f.log, []string{"write", "reopen", "reopen", "reopen", "reopen", "reopen", "check"}) {
		t.Fatal(err, s.recoveries, f.log)
	}
}
