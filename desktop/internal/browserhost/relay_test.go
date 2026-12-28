package browserhost

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/desktop/internal/browserwire"
)

type rig struct {
	t       *testing.T
	browser *io.PipeWriter // what the extension says
	heard   *io.PipeReader // what it is told
	apps    chan net.Conn  // OhMyTai's end of each connection
	up      chan bool      // whether OhMyTai is there, per try
	done    chan error
}

func begin(t *testing.T) *rig {
	t.Helper()
	in, browser := io.Pipe()
	heard, out := io.Pipe()
	r := &rig{t: t, browser: browser, heard: heard, apps: make(chan net.Conn, 8), up: make(chan bool, 8), done: make(chan error, 1)}
	relay := &Relay{In: in, Out: out,
		Dial: func() (io.ReadWriteCloser, error) {
			if !<-r.up {
				return nil, errors.New("not there")
			}
			mine, theirs := net.Pipe()
			r.apps <- theirs
			return mine, nil
		},
		Retry: func(time.Duration) <-chan time.Time { c := make(chan time.Time, 1); c <- time.Time{}; return c },
	}
	go func() { r.done <- relay.Run() }()
	t.Cleanup(func() {
		browser.Close()
		close(r.up)
	})
	return r
}

// say writes one frame as the extension would, whatever is in it.
func (r *rig) say(body string) {
	r.t.Helper()
	b := append(binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body...)
	if _, err := r.browser.Write(b); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) app() net.Conn {
	r.t.Helper()
	r.up <- true
	select {
	case c := <-r.apps:
		c.SetDeadline(time.Now().Add(5 * time.Second))
		return c
	case <-time.After(5 * time.Second):
		r.t.Fatal("no connection")
		return nil
	}
}

func (r *rig) ended() error {
	r.t.Helper()
	select {
	case err := <-r.done:
		return err
	case <-time.After(5 * time.Second):
		r.t.Fatal("still running")
		return nil
	}
}

func next(t *testing.T, from io.Reader) string {
	t.Helper()
	b, err := browserwire.Read(from)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// tell has OhMyTai speak and waits until the extension has heard: the relay
// has then taken the connection for its own.
func (r *rig) tell(app net.Conn, ask uint32) {
	r.t.Helper()
	go browserwire.Write(app, browserwire.Down{Ask: ask})
	next(r.t, r.heard)
}

func TestRelaysAndReconnects(t *testing.T) {
	r := begin(t)
	app := r.app()
	r.tell(app, 1)
	// What is passed on is written anew: only the fields there are.
	r.say(`{ "host" : "a.example", "ver" : "1.0.0" }`)
	if got := next(t, app); got != `{"ver":"1.0.0","host":"a.example"}` {
		t.Fatal(got)
	}
	// OhMyTai goes and comes back.
	app.Close()
	r.up <- false
	r.up <- false
	app = r.app()
	r.tell(app, 2)
	r.say(`{"ver":"1.0.0","host":"b.example","ask":2}`)
	if got := next(t, app); got != `{"ver":"1.0.0","host":"b.example","ask":2}` {
		t.Fatal(got)
	}
	r.browser.Close()
	if err := r.ended(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Read(make([]byte, 1)); err == nil {
		t.Fatal("the line to OhMyTai stays open")
	}
}

func TestOffEndsIt(t *testing.T) {
	r := begin(t)
	app := r.app()
	go browserwire.Write(app, browserwire.Down{Off: true})
	if err := r.ended(); err != nil {
		t.Fatal(err)
	}
	// Off is not the extension's business.
	r.heard.CloseWithError(io.EOF)
}

func TestSaidWhileAwayIsDropped(t *testing.T) {
	r := begin(t)
	r.say(`{"ver":"1.0.0","host":"old.example"}`)
	// Read only once the first has been dealt with; this one may still be on
	// its way when the line is there.
	r.say(`{"ver":"1.0.0","host":"later.example"}`)
	app := r.app()
	got := make(chan []byte, 4)
	go func() {
		for {
			b, err := browserwire.Read(app)
			if err != nil {
				return
			}
			got <- b
		}
	}()
	r.tell(app, 1)
	r.say(`{"ver":"1.0.0","host":"new.example"}`)
	for {
		select {
		case b := <-got:
			switch string(b) {
			case `{"ver":"1.0.0","host":"old.example"}`:
				t.Fatal("kept while there was no line")
			case `{"ver":"1.0.0","host":"new.example"}`:
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("nothing")
		}
	}
}

// Anything but a message ends the helper, and none of it reaches OhMyTai.
func TestWhatIsNoMessageGoesNowhere(t *testing.T) {
	for _, bad := range []string{
		`{"ver":"1.0.0","host":"a.example","url":"http://a.example/secret?token=secret"}`,
		`{"ver":"1.0.0","host":"a.example/secret"}`,
		`{"ver":"1.0.0","title":"secret"}`,
		`secret`,
		string(bytes.Repeat([]byte("s"), browserwire.MaxMessage+1)),
	} {
		r := begin(t)
		app := r.app()
		r.tell(app, 1)
		got := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(app); got <- b }()
		go r.say0(bad)
		if r.ended() == nil {
			t.Fatal("accepted", bad[:10])
		}
		if b := <-got; len(b) != 0 {
			t.Fatalf("passed on %q", b)
		}
	}
}

// say0 is say for a frame that may not be read to its end.
func (r *rig) say0(body string) {
	_, _ = r.browser.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body...))
}

func TestWhere(t *testing.T) {
	path := filepath.Join(t.TempDir(), browserwire.Sidecar)
	for body, ok := range map[string]bool{`{"app":"x"}`: true, `{"socket":"s"}`: true, `{}`: false, `{"app":"x","run":"y"}`: false, `no`: false} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadWhere(path); (err == nil) != ok {
			t.Error(body, err)
		}
	}
}

// The helper carries what OhMyTai wants and the icon that answers, both written
// anew; one too large ends it like anything else that is no message.
func TestCarriesAnIcon(t *testing.T) {
	r := begin(t)
	app := r.app()
	go browserwire.Write(app, browserwire.Down{Want: "a.example"})
	if got := next(t, r.heard); got != `{"want":"a.example"}` {
		t.Fatal(got)
	}
	icon := browserwire.Icon{Ver: "1.0.0", Of: "a.example", PNG: bytes.Repeat([]byte{1}, browserwire.MaxIcon)}
	var want bytes.Buffer
	if err := browserwire.Write(&want, icon); err != nil {
		t.Fatal(err)
	}
	go r.say0(string(want.Bytes()[4:]))
	got, err := browserwire.ReadUp(app)
	if err != nil || !bytes.Equal(got, want.Bytes()[4:]) {
		t.Fatal(err, len(got))
	}
	left := make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(app); left <- b }()
	go r.say0(`{"ver":"1.0.0","of":"a.example","png":"` + base64.StdEncoding.EncodeToString(make([]byte, browserwire.MaxIcon+1)) + `"}`)
	if r.ended() == nil {
		t.Fatal("accepted")
	}
	if b := <-left; len(b) != 0 {
		t.Fatal("passed on", len(b))
	}
}
