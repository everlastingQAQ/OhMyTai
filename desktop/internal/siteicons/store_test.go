package siteicons

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"

	"ohmytai/desktop/internal/paths"
)

func picture(t *testing.T, side int, shade byte) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	img.Set(0, 0, color.NRGBA{R: shade, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func store(t *testing.T) (*Store, paths.Layout) {
	t.Helper()
	l := paths.In(filepath.Join(t.TempDir(), "data"))
	return New(l, ""), l
}

func TestPictures(t *testing.T) {
	s, l := store(t)
	if !s.Wants("a.example") || s.Get("a.example") != nil || len(files(t, l.Dir)) != 0 {
		t.Fatal("something out of nothing")
	}
	s.Forget("a.example")
	if _, err := os.Stat(l.SiteIcons); !os.IsNotExist(err) {
		t.Fatal("looking made a directory", err)
	}
	// What is kept is written anew: what else was in it is gone.
	raw := append(picture(t, 32, 9), "PAGE-SECRET"...)
	if !s.Put("a.example", raw) {
		t.Fatal("not taken")
	}
	got := s.Get("a.example")
	img, err := png.Decode(bytes.NewReader(got))
	if err != nil || img.Bounds().Dx() != 32 || bytes.Contains(got, []byte("SECRET")) {
		t.Fatal(err, got)
	}
	names := files(t, l.SiteIcons)
	if len(names) != 1 || !regexp.MustCompile(`^s([0-9a-f]{8}){1,8}-[0-9a-f]{32}\.png$`).MatchString(names[0]) || !ours(names[0]) {
		t.Fatal(names)
	}
	if s.Wants("a.example") || !s.Wants("b.example") {
		t.Fatal("wants")
	}
	if s.Put("a.example", picture(t, 32, 9)) {
		t.Fatal("the same was a change")
	}
	if !s.Put("a.example", picture(t, 32, 10)) {
		t.Fatal("another was none")
	}
	huge := picture(t, MaxSide+1, 1)
	cut := picture(t, 16, 1)
	for name, bad := range map[string][]byte{
		"nothing": nil, "no picture": []byte("<svg/>"), "too wide": huge, "cut off": cut[:len(cut)-16],
		"too many bytes": append(picture(t, 16, 1), make([]byte, MaxRaw)...),
	} {
		if s.Put("b.example", bad) || s.Get("b.example") != nil {
			t.Fatal("taken", name)
		}
	}
	if !s.Put("b.example", picture(t, MaxSide, 1)) {
		t.Fatal("the largest")
	}
	// A new process finds what is there; what was spoilt goes.
	again := New(l, "")
	if again.Wants("a.example") || again.Get("a.example") == nil {
		t.Fatal("not found again")
	}
	if err := os.WriteFile(filepath.Join(l.SiteIcons, name("a.example")), []byte("spoilt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if again.Get("a.example") != nil || len(files(t, l.SiteIcons)) != 1 || !again.Wants("a.example") {
		t.Fatal(files(t, l.SiteIcons))
	}
	// A header alone is not a picture: what does not decode to its end goes and
	// is asked for again.
	for _, spoil := range [][]byte{again.Get("b.example")[:40], append(again.Get("b.example")[:40:40], make([]byte, 100)...)} {
		if err := os.WriteFile(filepath.Join(l.SiteIcons, name("a.example")), spoil, 0o600); err != nil {
			t.Fatal(err)
		}
		cold := New(l, "")
		if cold.Get("a.example") != nil || len(files(t, l.SiteIcons)) != 1 || !cold.Wants("a.example") {
			t.Fatal("half a picture", files(t, l.SiteIcons))
		}
	}
	// An old one is asked for again, and stays meanwhile.
	again.now = func() time.Time { return time.Now().Add(keepFor + time.Hour) }
	if !again.Wants("b.example") || again.Get("b.example") == nil {
		t.Fatal("old")
	}
}

func TestForgetting(t *testing.T) {
	s, l := store(t)
	hosts := []string{"example.com", "a.example.com", "b.a.example.com", "c.example.com", "other.com", "notexample.com",
		"x.co.uk", "y.co.uk", "intranet", "wiki.intranet", "1.2.3.4.5.6.7.8.deep.example"}
	for _, host := range hosts {
		if !s.Put(host, picture(t, 16, 1)) || !ours(name(host)) {
			t.Fatal(host)
		}
	}
	kept := func(gone ...string) {
		t.Helper()
		for _, host := range hosts {
			if (s.Get(host) == nil) != slices.Contains(gone, host) {
				t.Error(host, "kept", s.Get(host) != nil)
			}
		}
	}
	s.Forget()
	kept()
	// The site and what is under it go, and nothing besides: not what it is
	// under, nor what shares a name with it.
	s.Forget("a.example.com")
	kept("a.example.com", "b.a.example.com")
	// So what was kept after a site had been left out stays when the list is
	// swept again.
	if !s.Put("example.com", picture(t, 16, 2)) {
		t.Fatal("again")
	}
	s.Forget("a.example.com")
	kept("a.example.com", "b.a.example.com")
	s.Forget("intranet", "3.4.5.6.7.8.deep.example")
	kept("a.example.com", "b.a.example.com", "intranet", "wiki.intranet", "1.2.3.4.5.6.7.8.deep.example")
	// Also what another process wrote meanwhile.
	if !New(l, "").Put("late.other.com", picture(t, 16, 1)) {
		t.Fatal("late")
	}
	s.Forget("other.com", "co.uk", "example.com", "notexample.com")
	if len(files(t, l.SiteIcons)) != 0 {
		t.Fatal(files(t, l.SiteIcons))
	}
}

// A write that was cut short leaves a file beside the icons; it goes, and
// nothing that is not this store's.
func TestLeftovers(t *testing.T) {
	s, l := store(t)
	if !s.Put("a.example", picture(t, 16, 1)) {
		t.Fatal("not taken")
	}
	left := []string{"." + name("a.example") + ".tmp-123", "." + name("b.example") + ".tmp-4567"}
	others := []string{".notes.tmp-1", name("b.example") + ".tmp-1", ".x.png.tmp-2"}
	for _, file := range append(left, others...) {
		if err := os.WriteFile(filepath.Join(l.SiteIcons, file), []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	New(l, "").Forget()
	want := append(others, name("a.example"))
	slices.Sort(want)
	if got := files(t, l.SiteIcons); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestTheDirectoryIsBounded(t *testing.T) {
	s, l := store(t)
	s.maxFiles = 3
	at := time.Now().Add(-time.Hour)
	for i := range 6 {
		s.now = func() time.Time { return at.Add(time.Duration(i) * time.Second) }
		if !s.Put(fmt.Sprintf("s%d.example", i), picture(t, 16, 1)) {
			t.Fatal(i)
		}
	}
	if len(files(t, l.SiteIcons)) != 3 || s.Get("s0.example") != nil || s.Get("s5.example") == nil {
		t.Fatal(files(t, l.SiteIcons))
	}
}

// Wants is asked where time is counted: it does not wait for the disk.
func TestWantsDoesNotWaitForTheDisk(t *testing.T) {
	s, _ := store(t)
	s.Put("a.example", picture(t, 16, 1))
	s.disk.Lock()
	defer s.disk.Unlock()
	answered := make(chan bool, 1)
	go func() { answered <- s.Wants("b.example") && !s.Wants("a.example") }()
	select {
	case ok := <-answered:
		if !ok {
			t.Fatal("wrong")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waited")
	}
}
