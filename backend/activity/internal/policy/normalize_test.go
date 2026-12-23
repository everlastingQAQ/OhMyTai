package policy

import (
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/span"
)

func TestNormalizeIdentityAndPolicy(t *testing.T) {

	apps := map[string]Rule{"Browser": {Policy: InputOnly, Category: span.Work}, "Hidden": {Policy: Exclude}}
	domains := map[string]Rule{
		"VIDEO.example.": {Policy: Standard}, "learn.example": {Category: span.Study},
		"private.example": {Policy: Exclude}, "child.private.example": {Policy: Standard},
	}
	c, err := Compile(apps, domains)
	if err != nil {
		t.Fatal(err)
	}
	clear(apps)
	clear(domains)
	r := span.Range{Start: 1, End: 61}
	for _, tc := range []struct {
		state       State
		app, domain string
		want        span.Span
	}{
		{Active, "BROWSER", "LEARN.example.", must(span.Foreground(r, span.Active, span.Identity{App: "Browser", Domain: "learn.example", Category: span.Study}))},
		{ForegroundVideo, "Browser", "video.example", must(span.Foreground(r, span.Video, span.Identity{App: "Browser", Domain: "video.example", Category: span.Work}))},
		{ForegroundVideo, "Browser", "learn.example", must(span.Background(r))},
		{Idle, "Browser", "", must(span.Background(r))},
		{Active, "Hidden", "invalid/path", must(span.Stopped(r, span.Excluded))},
		{Active, "Unregistered", "child.private.example", must(span.Stopped(r, span.Excluded))},
		{Paused, "Hidden", "invalid/path", must(span.Stopped(r, span.Paused))},
		{Locked, "Browser", "learn.example", must(span.Stopped(r, span.Locked))},
		{Sleeping, "Browser", "learn.example", must(span.Stopped(r, span.Sleeping))},
		{Unknown, "Unregistered", "invalid/path", must(span.Stopped(r, span.Unknown))},
		{BackgroundAudio, "Hidden", "private.example", must(span.Background(r))},
		{UnattendedAI, "Unregistered", "invalid/path", must(span.Background(r))},
	} {
		e := Input{Start: time.Unix(1, 0), End: time.Unix(61, 0), State: tc.state, App: tc.app, Domain: tc.domain}

		if got, err := c.normalize(e); err != nil || got != tc.want {
			t.Errorf("state %d: got %+v, want %+v", tc.state, got, tc.want)
		}
	}
}

func TestValidation(t *testing.T) {
	c, err := Compile(map[string]Rule{"Editor": {}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1, 0)
	e := Input{Start: start, End: start.Add(span.MaxEvent), App: "editor", State: Active}
	v, err := c.normalize(e)
	if err != nil || v.Identity().Category != span.Other {
		t.Fatal("24h boundary or default category")
	}
	for _, bad := range []Input{
		{Start: start, End: start.Add(span.MaxEvent + time.Second), State: Paused},
		{Start: start, End: start.Add(time.Nanosecond), State: Unknown},
		{Start: start, End: start.Add(time.Second), State: State(255)},
		{Start: start, End: start.Add(time.Second), State: Active, App: "missing"},
		{Start: start, End: start.Add(time.Second), State: Active, App: "editor", Domain: "invalid/path"},
	} {
		if batch, err := c.NormalizeBatch([]Input{e, bad}); err == nil || batch != nil {
			t.Fatal("accepted invalid observation")
		}
	}
}

func must(v span.Span, err error) span.Span {
	if err != nil {
		panic(err)
	}
	return v
}

func TestCompile(t *testing.T) {
	for _, bad := range []map[string]Rule{
		{"Browser": {}, "BROWSER": {}}, {"Editor": {Policy: 255}}, {strings.Repeat("界", 33): {}}, {" ": {}}, {"A": {Category: "invalid"}},
	} {
		if _, err := Compile(bad, nil); err == nil {
			t.Fatal("invalid app rules accepted")
		}
	}
	for _, bad := range []map[string]Rule{
		{"host.example": {}, "HOST.example.": {}}, {"": {}}, {"host.example": {Policy: 255}},
	} {
		if _, err := Compile(nil, bad); err == nil {
			t.Fatal("invalid domain rules accepted")
		}
	}
	if _, err := Compile(map[string]Rule{strings.Repeat("界", 32) + ".ExE": {}}, nil); err != nil {
		t.Fatal(err)
	}
}
