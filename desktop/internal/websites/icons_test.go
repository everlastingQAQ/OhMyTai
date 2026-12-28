package websites

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

// shelf stands in for the icons kept.
type shelf struct {
	has    map[string]string
	forgot []string
}

func (s *shelf) Wants(host string) bool { return s.has[host] == "" }
func (s *shelf) Put(host string, png []byte) bool {
	if string(png) == "bad" {
		return false
	}
	s.has[host] = string(png)
	return true
}
func (s *shelf) Get(host string) []byte {
	if s.has[host] == "" {
		return nil
	}
	return []byte(s.has[host])
}
func (s *shelf) Forget(sites ...string) { s.forgot = append(s.forgot, sites...) }

func TestIcons(t *testing.T) {
	s, m := service(t, `{"version":1,"enabled":true,"omit":["bank.example"]}`)
	kept := &shelf{has: map[string]string{}}
	s.Icons = kept
	if _, err := s.SiteIcons([]string{"a.example"}); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	s.Open()
	// What a restored or an earlier file leaves out keeps nothing.
	if !slices.Equal(kept.forgot, []string{"bank.example"}) {
		t.Fatal(kept.forgot)
	}
	m.took()
	front := func() string { return s.Front(t.Context(), 1, 1, false) }
	// Asked for after the site was told, while there is none.
	if front() != "a.example" || m.took() != "front, want a.example" {
		t.Fatal("not asked")
	}
	rev, _ := s.View()
	s.keepIcon("a.example", []byte("png"))
	if after, _ := s.View(); after.Rev <= rev.Rev {
		t.Fatal("a new icon was not told")
	}
	// Kept: should it go later, it may be asked for on the same connection.
	if front() != "a.example" || m.took() != "again a.example, front" {
		t.Fatal("asked again")
	}
	delete(kept.has, "a.example")
	if front() != "a.example" || m.took() != "front, want a.example" {
		t.Fatal("an icon that went was not asked for")
	}
	// What cannot be kept is not asked for over and over.
	s.keepIcon("a.example", []byte("bad"))
	if m.took() != "" {
		t.Fatal("asked for a bad picture again")
	}
	s.keepIcon("a.example", []byte("png"))
	m.took()
	// A site left out is not asked about and takes nothing.
	m.host = "www2.bank.example"
	if front() != "" || m.took() != "front" {
		t.Fatal("asked about what is left out")
	}
	s.keepIcon("bank.example", []byte("png"))
	s.keepIcon("www2.bank.example", []byte("png"))
	// What came too late may be asked for once the site is recorded again.
	if len(kept.has) != 1 || m.took() != "again bank.example, again www2.bank.example" {
		t.Fatal(kept.has)
	}
	kept.forgot = nil
	if _, err := s.Update(Change{Omit: "https://a.example/secret"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kept.forgot, []string{"a.example"}) {
		t.Fatal(kept.forgot)
	}
	// Whatever is still kept, a site that is left out has none to show.
	kept.has["b.example"] = "png"
	got, err := s.SiteIcons([]string{"a.example", "b.example", "c.example"})
	if err != nil || strings.Join(slices.Collect(maps.Keys(got)), " ") != "b.example" {
		t.Fatal(got, err)
	}
	// Off: nothing is asked or taken; what there is stays for the history.
	if _, err := s.Update(Change{Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	m.took()
	m.host = "c.example"
	if front() != "" || m.took() != "" {
		t.Fatal("asked while off")
	}
	s.keepIcon("c.example", []byte("png"))
	if got, err := s.SiteIcons([]string{"b.example", "c.example"}); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
}
