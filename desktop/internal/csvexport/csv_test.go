package csvexport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/outfile"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/testlimit"
)

func day(date string) Day {
	start, _ := time.ParseInLocation(time.DateOnly, date, time.FixedZone("", -(3*3600+30*60)))
	return Day{Date: date, Offsets: []int{-(3*3600 + 30*60)},
		Intervals: []Interval{{Start: start, End: start.Add(time.Minute), App: "=1+1", Category: "@cmd"}},
		Totals:    []Total{{App: "-b", Category: "+c", Seconds: 5}, {App: "a, \"quoted\"", Category: "工作", Seconds: 60}}}
}

func source(_ context.Context, date string) (Day, error) { return day(date), nil }

func TestFileForASpreadsheet(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.csv")
	for kind, want := range map[Kind]string{
		Intervals: "\ufeff日期,开始,结束,应用,分类,秒,时区,网站\r\n2026-03-01,00:00:00,00:01:00,'=1+1,'@cmd,60,UTC-03:30,\r\n",
		Daily:     "\ufeff日期,应用,分类,秒,时区,网站\r\n2026-03-01,\"a, \"\"quoted\"\"\",工作,60,UTC-03:30,\r\n2026-03-01,'-b,'+c,5,UTC-03:30,\r\n",
	} {
		if err := Write(t.Context(), path, Request{Kind: kind, From: "2026-03-01", To: "2026-03-01", Zone: "UTC-3"}, source, nil); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != want {
			t.Fatalf("%q", b)
		}
	}
	for _, s := range []string{"=x", "+x", "-x", "@x", "\tx", "\rx", "＝x", "＋x", "－x", "＠x"} {
		if cell(s) != "'"+s {
			t.Fatalf("%q passes", s)
		}
	}
	for _, s := range []string{"", "x=1", "工作", "1"} {
		if cell(s) != s {
			t.Fatalf("%q changed", s)
		}
	}
}

func TestFailuresLeaveTheOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.csv")
	if err := os.WriteFile(path, []byte("older"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := Request{Kind: Daily, From: "2026-03-01", To: "2026-03-09"}
	same := func(label string) {
		t.Helper()
		b, _ := os.ReadFile(path)
		left, _ := os.ReadDir(dir)
		if string(b) != "older" || len(left) != 1 {
			t.Fatal(label, string(b), left)
		}
	}
	n := 0
	err := Write(t.Context(), path, r, func(ctx context.Context, date string) (Day, error) {
		if n++; n == 5 {
			return Day{}, errors.New("read failed")
		}
		return source(ctx, date)
	}, nil)
	if err == nil {
		t.Fatal("no error")
	}
	same("read")
	ctx, cancel := context.WithCancel(t.Context())
	if err := Write(ctx, path, r, source, func(done, _ int) {
		if done == 3 {
			cancel()
		}
	}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	same("cancel")
	for _, bad := range []Request{{Kind: Daily, From: "2026-03-02", To: "2026-03-01"}, {Kind: "x", From: "2026-03-01", To: "2026-03-01"},
		{Kind: Daily, From: "1969-12-31", To: "2026-01-01"}, {Kind: Daily, From: "2026-3-1", To: "2026-03-01"}} {
		if err := Write(t.Context(), path, bad, source, nil); !errors.Is(err, ErrRequest) {
			t.Fatal(bad, err)
		}
	}
	same("request")
}

func TestFullDisk(t *testing.T) {
	testlimit.Run(t, func(t *testing.T, full func(uint64)) {
		path := filepath.Join(t.TempDir(), "a.csv")
		if err := os.WriteFile(path, []byte("older"), 0o600); err != nil {
			t.Fatal(err)
		}
		full(1 << 10)
		err := Write(t.Context(), path, Request{Kind: Daily, From: "2026-01-01", To: "2026-12-31"}, source, nil)
		if !outfile.Full(err) {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != "older" {
			t.Fatal(string(b))
		}
	})
}

func TestCategoriesAsTheViewsName(t *testing.T) {
	set := settings.Default()
	set.Categories = []settings.Category{{ID: "Work", Name: "工作", Colour: "lake"}, {ID: "k00000001", Name: "写代码", Colour: "teal"}}
	set.Apps = []settings.App{{Name: "Editor", Category: "k00000001"}, {Name: "Loose", Category: settings.Uncategorized}}
	name := Categories(set, lang.ZH)
	for _, c := range []struct{ app, stored, want string }{
		{"editor", "work", "写代码"}, // the one it is in now, for all of its time
		{"Loose", "work", "未分类"},
		{"gone", "work", "工作"}, // not in the list: what it was stored with
		{"gone", "study", "未分类"},
		{"gone", "", "未分类"},
	} {
		if got := name(c.app, c.stored); got != c.want {
			t.Fatal(c, got)
		}
	}
}

func TestZoneText(t *testing.T) {
	for _, c := range []struct {
		name    string
		offsets []int
		want    string
	}{
		{"Asia/Shanghai", []int{8 * 3600}, "Asia/Shanghai UTC+08:00"},
		{"Local", []int{0, 0}, "UTC+00:00"},
		{"UTC+5", []int{19800}, "UTC+05:30"},
	} {
		if got := zoneText(c.name, c.offsets...); got != c.want {
			t.Fatal(got)
		}
	}
}
