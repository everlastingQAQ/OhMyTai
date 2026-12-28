package websites

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReduce(t *testing.T) {
	for typed, want := range map[string]string{
		"example.com": "example.com", " Example.COM ": "example.com", "www.example.com": "example.com",
		"https://www.example.com/account?id=1#x": "example.com", "user:pass@example.com:8080/a": "example.com",
		"https://a.b.example.co.uk/": "a.b.example.co.uk", "example.com.": "example.com",
		"": "", "localhost": "", "nas.local": "", "http://router.lan/admin": "", "127.0.0.1": "", "nonsense": "", "two words.com": "", "http://[::1]/": "",
	} {
		if got := Reduce(typed); got != want {
			t.Errorf("%q: %q, want %q", typed, got, want)
		}
	}
	if !Omitted([]string{"example.com"}, "a.example.com") || Omitted([]string{"example.com"}, "notexample.com") || Omitted(nil, "") {
		t.Fatal("what is under a site")
	}
}

func TestTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if d, state := Load(path, now); state != StateOK || d.Enabled || len(d.Omit) != 0 {
		t.Fatal(d, state)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reading made a file")
	}
	d := New()
	d.Enabled, d.Omit = true, []string{"a.example"}
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	if got, state := Load(path, now); state != StateOK || !got.Enabled || !slices.Equal(got.Omit, d.Omit) {
		t.Fatal(got, state)
	}
	// A later version's stays; what makes no sense is set aside. Both are off.
	for body, want := range map[string]string{
		`{"version":2,"enabled":true}`:                                  StateNewer,
		`{"version":1,"enabled":true,"more":1}`:                         StateReset,
		`{"version":1,"enabled":true,"omit":["https://a.example"]}`:     StateReset,
		`{"version":1,"enabled":true,"omit":["a.example","a.example"]}`: StateReset,
		`{`:                              StateReset,
		`{"version":1,"enabled":true} x`: StateReset,
		strings.Repeat(" ", MaxBytes) + `{"version":1,"enabled":true}`: StateReset,
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, state := Load(path, now)
		if state != want || got.Enabled {
			t.Fatal(body[:min(len(body), 40)], state, got)
		}
		_, err := os.Stat(path)
		if (err == nil) != (want == StateNewer) {
			t.Fatal(want, err)
		}
	}
	// Two full lists meet in a restore: none is lost, and the file of them is
	// one that can be read.
	two := New()
	for i := range MaxOmit {
		two.Omit = append(two.Omit, fmt.Sprintf("a%d.example", i))
	}
	restored := []string{}
	for i := range MaxOmit {
		restored = append(restored, fmt.Sprintf("b%d.example", i))
	}
	merged := Merge(two, restored)
	if err := Save(path, merged); err != nil || len(merged.Omit) != 2*MaxOmit {
		t.Fatal(err, len(merged.Omit))
	}
	if got, state := Load(path, now); state != StateOK || !slices.Equal(got.Omit, merged.Omit) {
		t.Fatal(state, len(got.Omit))
	}
	// What would not fit is refused rather than written and then set aside.
	long := strings.Repeat("a", 60) + ".example"
	for i := 0; len(merged.Omit)*len(long) < MaxBytes; i++ {
		merged.Omit = append(merged.Omit, fmt.Sprintf("s%d.%s", i, long))
	}
	if _, err := merged.Encode(); err == nil {
		t.Fatal("too big a file")
	}
}

// machine stands in for the computer, the link and the listener.
type machine struct {
	did       []string
	fail      string
	taken     []string
	host      string
	connected map[string]bool
}

func (m *machine) do(what string) error {
	m.did = append(m.did, what)
	if m.fail == what {
		return errors.New("failed")
	}
	return nil
}
func (m *machine) Install() error              { return m.do("install") }
func (m *machine) Register() ([]string, error) { return m.taken, m.do("register") }
func (m *machine) Unregister() error           { return m.do("unregister") }
func (m *machine) Folder() string              { return "folder" }
func (m *machine) Start() error                { return m.do("listen") }
func (m *machine) Close(off bool)              { m.do(fmt.Sprint("close off=", off)) }
func (m *machine) Connected() map[string]bool  { return m.connected }
func (m *machine) Front(context.Context, uint32, uint64, bool) string {
	m.do("front")
	return m.host
}

func (m *machine) Want(_ uint32, _ uint64, host string) { m.do("want " + host) }
func (m *machine) Again(host string)                    { m.do("again " + host) }

func (m *machine) took() string {
	s := strings.Join(m.did, ", ")
	m.did = nil
	return s
}

func service(t *testing.T, body string) (*Service, *machine) {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if body != "" {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := &machine{host: "a.example", connected: map[string]bool{"chrome": true}}
	return &Service{Path: path, Setup: m, Link: m, Listener: m}, m
}

var yes, no = true, false

func TestSwitch(t *testing.T) {
	s, m := service(t, "")
	if _, err := s.View(); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if _, err := s.Update(Change{Enabled: &yes}); !errors.Is(err, ErrClosed) || m.took() != "" {
		t.Fatal(err)
	}
	s.Open()
	// Off: nothing is put anywhere, nothing asked, nothing told.
	if got := m.took(); got != "unregister" {
		t.Fatal(got)
	}
	if s.Front(t.Context(), 1, 1, true) != "" || m.took() != "" {
		t.Fatal("asked while off")
	}
	if v, _ := s.View(); v.Enabled || v.Browsers[0].Connected {
		t.Fatal(v)
	}
	v, err := s.Update(Change{Enabled: &yes})
	if err != nil || !v.Enabled || !v.Browsers[0].Connected || v.Browsers[1].Connected || v.Folder != "folder" {
		t.Fatal(v, err)
	}
	if got := m.took(); got != "install, listen, register" {
		t.Fatal(got)
	}
	if got := s.Front(t.Context(), 1, 1, true); got != "a.example" {
		t.Fatal(got)
	}
	m.took()
	// Closing for the end of the program keeps the registration.
	s.Reload()
	if got := m.took(); got != "install, register" {
		t.Fatal(got)
	}
	if _, err := s.Update(Change{Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	if got := m.took(); got != "unregister, close off=true" {
		t.Fatal(got)
	}
	if _, err := s.Update(Change{Enabled: &yes}); err != nil {
		t.Fatal(err)
	}
	m.took()
	s.Close()
	if got := m.took(); got != "close off=false" {
		t.Fatal(got)
	}
	s.Open()
	if m.took() != "" {
		t.Fatal("opened again after the end")
	}
}

func TestSitesLeftOut(t *testing.T) {
	s, m := service(t, `{"version":1,"enabled":true,"omit":[]}`)
	s.Open()
	v, err := s.Update(Change{Omit: "https://www.Example.com/a?b"})
	if err != nil || !slices.Equal(v.Omit, []string{"example.com"}) {
		t.Fatal(v, err)
	}
	m.host = "deep.example.com"
	if got := s.Front(t.Context(), 1, 1, false); got != "" {
		t.Fatal(got)
	}
	if v, err = s.Update(Change{Omit: "example.com"}); err != nil || len(v.Omit) != 1 {
		t.Fatal(v, err)
	}
	if _, err := s.Update(Change{Omit: "not a site"}); !errors.Is(err, ErrSite) {
		t.Fatal(err)
	}
	if v, err = s.Update(Change{Keep: "example.com"}); err != nil || len(v.Omit) != 0 {
		t.Fatal(v, err)
	}
	if got := s.Front(t.Context(), 1, 1, false); got != "deep.example.com" {
		t.Fatal(got)
	}
	for i := range MaxOmit {
		if _, err := s.Update(Change{Omit: fmt.Sprintf("s%d.example", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Update(Change{Omit: "more.example"}); !errors.Is(err, ErrFull) {
		t.Fatal(err)
	}
}

func TestAFileThatIsNotOursToChange(t *testing.T) {
	const newer = `{"version":2,"enabled":true}`
	s, m := service(t, newer)
	s.Open()
	// Nor is what a later version registered ours to take away.
	if got := m.took(); got != "" {
		t.Fatal(got)
	}
	if v, err := s.View(); err != nil || v.Enabled || v.File != StateNewer {
		t.Fatal(v, err)
	}
	if _, err := s.Update(Change{Enabled: &yes}); !errors.Is(err, ErrReadOnly) {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(s.Path); string(b) != newer {
		t.Fatal(string(b))
	}
}

func TestWhatFails(t *testing.T) {
	for _, step := range []string{"install", "listen", "register"} {
		s, m := service(t, "")
		s.Open()
		m.fail = step
		v, err := s.Update(Change{Enabled: &yes})
		if err != nil || !v.Failed || !v.Enabled {
			t.Fatal(step, v, err)
		}
		m.fail = ""
		m.took()
		// Switched to what it is: tried again.
		if v, err = s.Update(Change{Enabled: &yes}); err != nil || v.Failed || !strings.Contains(m.took(), "register") {
			t.Fatal(step, v, err)
		}
	}
	s, m := service(t, `{"version":1,"enabled":true,"omit":[]}`)
	m.taken = []string{"edge"}
	s.Open()
	if v, _ := s.View(); v.Browsers[0].Taken || !v.Browsers[1].Taken {
		t.Fatal(v.Browsers)
	}
}

// c1a513c took names of the local network for sites and wrote them as below.
// They are dropped, the rest of the list and the switch stand.
func TestLocalNamesOfAnEarlierList(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	written := "{\n  \"version\": 1,\n  \"enabled\": true,\n  \"omit\": [\n    \"bank.test\",\n    \"nas.local\",\n    \"router.lan\",\n    \"a.home.arpa\",\n    \"mail.example\"\n  ]\n}\n"
	if err := os.WriteFile(path, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	d, state := Load(path, time.Now())
	if state != StateOK || !d.Enabled || !slices.Equal(d.Omit, []string{"bank.test", "mail.example"}) {
		t.Fatal(state, d)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != written {
		t.Fatal("set aside or rewritten", err)
	}
	if err := Save(path, d); err != nil {
		t.Fatal(err)
	}
	// Everything else that is wrong stays damaged, with or without such a name.
	for _, list := range []string{
		`"nas.local","not a site"`, `"nas.local","https://bank.test/"`, `"nas.local","127.0.0.1"`, `"nas.local","a.test","a.test"`,
		`"localhost.","bank.test"`, `"NAS.local"`, `"two words.local"`,
	} {
		if _, err := Parse([]byte(`{"version":1,"enabled":true,"omit":[` + list + `]}`)); !errors.Is(err, ErrDamaged) {
			t.Fatal(list, err)
		}
	}
}
