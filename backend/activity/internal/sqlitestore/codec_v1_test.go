package sqlitestore

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

// Walk the domain, not the codec tables: a newly accepted observation must
// fail this test if the frozen writer cannot represent it.
func TestV1DomainCoverage(t *testing.T) {
	if maxSecondsV1 != 86400 || span.MaxEvent != maxSecondsV1*time.Second {
		t.Errorf("event limit %v and v1 limit %d seconds must both remain 24h", span.MaxEvent, maxSecondsV1)
	}
	if !slices.Equal(categoriesV1[:], []span.Category{"other", "work", "study", "communication", "entertainment"}) ||
		len(causesV1) != 6 || len(kindsV1) != 5 {
		t.Error("v1 vocabulary changed")
	}
	if len(span.Categories()) != len(categoriesV1) || len(span.StopCauses()) != len(causesV1) {
		t.Error("domain and v1 vocabularies differ")
	}
	for _, c := range categoriesV1 {
		if !c.Valid() {
			t.Errorf("v1 category %q missing in domain", c)
		}
	}
	for _, seconds := range []int64{1, 86400} {
		r := span.Range{Start: -1, End: seconds - 1}
		check := func(v span.Span, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			row, err := encodeV1(v)
			if err != nil {
				t.Errorf("no v1 encoding for %+v", v)
				return
			}
			if got, err := row.decode(); err != nil || got != v {
				t.Errorf("v1 round trip failed for %+v", v)
			}
		}
		check(span.Background(r))
		for _, c := range span.StopCauses() {
			check(span.Stopped(r, c))
		}
		for _, c := range span.Categories() {
			for _, k := range []span.Kind{span.Active, span.Video, span.Idle} {
				check(span.Foreground(r, k, span.Identity{App: "A", Category: c}))
			}
		}
	}
}

func TestV1Codes(t *testing.T) {
	id := span.Identity{App: "Other App", Domain: "host.example", Category: span.Work}
	for kind, wantKind := range []span.Kind{span.Silent, span.Idle, span.Video, span.Active, span.Stop} {
		for reason, wantCause := range []span.StopCause{span.LegacyStop, span.Unknown, span.Locked, span.Sleeping, span.Excluded, span.Paused} {
			for _, ident := range []span.Identity{{}, id} {
				r := rowV1{0, 86400, kind, reason, ident}
				valid := (kind == 4 || reason == 0) && ((kind > 0 && kind < 4) == (ident == id))
				v, err := r.decode()
				if !valid {
					if err != ErrIncompatible || v != (span.Span{}) {
						t.Fatalf("invalid combination accepted: %+v", r)
					}
					continue
				}
				if err != nil || v.Kind() != wantKind || (kind == 4 && v.Cause() != wantCause) || (kind != 4 && v.Cause() != 0) || v.Identity() != ident {
					t.Fatalf("bad decoding: %+v", r)
				}
				if got, err := encodeV1(v); err != nil || got != r {
					t.Fatalf("bad encoding: %+v", got)
				}
			}
		}
	}
	for _, r := range []rowV1{
		{kind: -1, end: 1}, {kind: 5, end: 1}, {kind: 4, reason: -1, end: 1}, {kind: 4, reason: 6, end: 1}, {kind: 4, end: 86401},
		{start: math.MinInt64, end: math.MaxInt64}, {start: time.Time{}.Unix(), end: time.Time{}.Unix() + 1},
		{kind: 3, end: 1, id: span.Identity{App: "Editor", Domain: "HOST.example.", Category: span.Work}},
		{kind: 3, end: 1, id: span.Identity{App: strings.Repeat("界", 33), Category: span.Work}},
		{kind: 3, end: 1, id: span.Identity{App: "Editor", Category: "unknown"}},
	} {
		if _, err := r.decode(); err != ErrIncompatible {
			t.Fatalf("accepted %+v", r)
		}
	}
	if _, err := encodeV1(span.Span{}); err != ErrIncompatible {
		t.Fatal("encoded zero span")
	}
}

// The Unix second just before Go's internal count from year 1 wraps.
const lastBeforeWrap int64 = 9223371974719179007

func TestHistoricalTimeOrder(t *testing.T) {
	const last = lastBeforeWrap
	for _, r := range []rowV1{
		{start: last - 86400, end: last, kind: 4},
		{start: last + 1, end: last + 2, kind: 4},
	} {
		v, err := r.decode()
		if err != nil || v.Range() != (span.Range{Start: r.start, End: r.end}) {
			t.Fatalf("rejected valid boundary row %+v: %v", r, err)
		}
	}
	wrap := rowV1{start: last, end: last + 1, kind: 4}
	if _, err := wrap.decode(); err != ErrIncompatible {
		t.Fatalf("accepted reversed Go time: %v", err)
	}
	bad := fmt.Sprintf("(%d,%d,4,'','','')", last, last+1)
	for _, rows := range []string{bad, "(0,60,3,'Editor','','work')," + bad + fmt.Sprintf(",(%d,%d,4,'','','')", last+1, last+2)} {
		path := syntheticDB(t, testE4DDL, "INSERT INTO spans VALUES "+rows)
		rejectUnchanged(t, path)
	}
	// v1 has the same time bounds. Neither the read nor the edit may consume
	// any valid prefix when the next row crosses the wrap.
	path := syntheticDB(t, testV1DDL, "PRAGMA application_id=0x4f4d5441", "PRAGMA user_version=1",
		fmt.Sprintf("INSERT INTO spans VALUES (%d,%d,4,'','','',0),(%d,%d,4,'','','',0)", last-1, last, last, last+1))
	before := contents(t, path)
	db := openDB(t, path)
	window := span.Range{Start: last - 1, End: last + 1}
	if rows, err := db.Intersect(t.Context(), window); err != ErrIncompatible || rows != nil {
		t.Fatalf("invalid v1 read %v: %v", rows, err)
	}
	if err := db.Update(t.Context(), func(e record.Editor) error {
		rows, err := e.Intersect(t.Context(), window)
		if rows != nil {
			t.Fatal("editor exposed partial rows")
		}
		return err
	}); err != ErrIncompatible {
		t.Fatalf("invalid edit: %v", err)
	}
	if err := db.Close(); err != nil || !bytes.Equal(before, contents(t, path)) {
		t.Fatal("invalid v1 database changed")
	}
}
