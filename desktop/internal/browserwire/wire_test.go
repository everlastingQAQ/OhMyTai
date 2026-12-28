package browserwire_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/browserwire"
)

// The cases the extension is tested against too: what it makes of an address is
// something this end accepts, and nothing it throws away is.
func TestWhatTheExtensionSendsIsAccepted(t *testing.T) {
	var cases [][2]string
	b, err := os.ReadFile("testdata/urls.json")
	if err != nil || json.Unmarshal(b, &cases) != nil || len(cases) < 20 {
		t.Fatal(err, len(cases))
	}
	for _, c := range cases {
		if c[1] != "" && !browserwire.Host(c[1]) {
			t.Errorf("%s: %q is refused", c[0], c[1])
		}
		if browserwire.Host(c[0]) {
			t.Errorf("a whole address is accepted: %s", c[0])
		}
	}
}

func TestOnlyAName(t *testing.T) {
	for _, s := range []string{"a.example", "a-b.example.co.uk", "local.example", "lan.example.com", "home.example", "a.locals", "a.homearpa", "xn--fiqs8s.example", "1.example", strings.Repeat("a", 63) + ".example"} {
		if !browserwire.Host(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "localhost", "example", "a.localhost", "nas.local", "nas.localdomain", "router.lan", "pi.home.arpa", "home.arpa", "a.b.internal", "nas.home", "wiki.corp", "127.0.0.1", "192.168.1.1", "[::1]", "a.example:80", "a.example/path",
		"a.example?q=1", "a.example#f", "user@a.example", "user:pass@a.example", "A.example", "a.example.", ".a.example", "a..example",
		"-a.example", "a-.example", "a_b.example", "a b.example", "例子.example", "a.example\n", "http://a.example",
		strings.Repeat("a", 64) + ".example", strings.Repeat("a.", 126) + "example"} {
		if browserwire.Host(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

// Whatever passes here the store takes as it is: a name is never refused, or
// changed, further in.
func TestTheStoreTakesEveryName(t *testing.T) {
	store, err := activity.Open(filepath.Join(t.TempDir(), "a.db"), activity.Rules{Apps: map[string]activity.Rule{"Browser": {}}})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r := rand.New(rand.NewPCG(434, 1))
	const letters = "aaaaaaaabbzz09-...._A:/@ "
	passed := 0
	for range 200000 {
		b := make([]byte, 1+r.IntN(20))
		for i := range b {
			b[i] = letters[r.IntN(len(letters))]
		}
		if s := string(b); browserwire.Host(s) {
			passed++
			if _, _, err := store.ForegroundPolicy("Browser", s); err != nil {
				t.Fatalf("%q: %v", s, err)
			}
			if s != strings.ToLower(s) {
				t.Fatalf("%q", s)
			}
		}
	}
	if passed < 1000 {
		t.Fatal("too few names to say anything", passed)
	}
}

func frame(body string) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body...)
}

func TestFraming(t *testing.T) {
	var buf bytes.Buffer
	up := browserwire.Up{Ver: "1.0.0", Host: "a.example", Ask: 7}
	if err := browserwire.Write(&buf, up); err != nil {
		t.Fatal(err)
	}
	body, err := browserwire.Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := browserwire.ParseUp(body); err != nil || got != up {
		t.Fatal(got, err)
	}
	if _, err := browserwire.Read(&buf); err != io.EOF {
		t.Fatal(err)
	}
	for name, in := range map[string][]byte{
		"nothing to it": frame(""),
		"too long":      frame(strings.Repeat("x", browserwire.MaxMessage+1)),
		"endless":       {0xff, 0xff, 0xff, 0xff},
		"cut short":     frame("{}")[:5],
		"half a head":   {1, 0},
	} {
		if b, err := browserwire.Read(bytes.NewReader(in)); err == nil {
			t.Error(name, b)
		}
	}
	if browserwire.Write(io.Discard, browserwire.Up{Ver: "1", Host: strings.Repeat("a", browserwire.MaxMessage)}) == nil {
		t.Error("too long was written")
	}
}

// Nothing but the fields there are gets through: not a path, an address, a
// title or anything beside them.
func TestNothingElseIsAMessage(t *testing.T) {
	good := `{"ver":"1.0.0","host":"a.example"}`
	if _, err := browserwire.ParseUp([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		``, `null`, `[]`, `"a.example"`, `{`, good + good, good + " x", good + " ",
		`{"ver":"1.0.0","host":"a.example","url":"http://a.example/secret"}`,
		`{"ver":"1.0.0","host":"a.example","title":"secret"}`,
		`{"ver":"1.0.0","host":"a.example/secret"}`,
		`{"ver":"1.0.0","host":"http://a.example"}`,
		`{"ver":"secret","host":""}`,
		`{"host":"a.example"}`,
		`{"ver":"1.0.0","host":1}`,
		`{"ver":"1.0.0","host":"","ask":-1}`,
	} {
		if v, err := browserwire.ParseUp([]byte(s)); err == nil {
			t.Error(s, v)
		}
	}
	for _, s := range []string{`{"ask":1,"run":"x"}`, `{"have":"../x"}`, `{"off":"yes"}`} {
		if v, err := browserwire.ParseDown([]byte(s)); err == nil {
			t.Error(s, v)
		}
	}
}

func FuzzParseUp(f *testing.F) {
	f.Add([]byte(`{"ver":"1.0.0","host":"a.example","ask":2}`))
	f.Add([]byte(`{"ver":"1","host":"a.example/x"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		v, err := browserwire.ParseUp(b)
		if err != nil {
			return
		}
		if len(b) > browserwire.MaxMessage || v.Host != "" && !browserwire.Host(v.Host) || !browserwire.Version(v.Ver) {
			t.Fatalf("%q: %+v", b, v)
		}
	})
}
