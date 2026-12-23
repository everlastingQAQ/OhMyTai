package appid

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func samplePNG(t *testing.T, r, g, b uint8) (raw []byte, b64 string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	raw = buf.Bytes()
	return raw, base64.StdEncoding.EncodeToString(raw)
}

func TestValidatePNGAndKey(t *testing.T) {
	raw, b64 := samplePNG(t, 10, 20, 30)
	if !ValidatePNG(raw) {
		t.Fatal("valid PNG rejected")
	}
	got, ok := DecodeIconPNG(b64)
	if !ok || !bytes.Equal(got, raw) {
		t.Fatal("DecodeIconPNG failed")
	}
	if ValidatePNG(nil) || ValidatePNG([]byte("not a png")) || ValidatePNG(append(bytes.Clone(pngMagic), []byte("bad")...)) {
		t.Fatal("invalid PNG accepted")
	}
	big := append(bytes.Clone(raw), make([]byte, MaxIconBytes)...)
	if ValidatePNG(big) {
		t.Fatal("oversized PNG accepted")
	}
	if _, ok := DecodeIconPNG(base64.StdEncoding.EncodeToString(big)); ok {
		t.Fatal("oversized base64 PNG accepted")
	}
	id := Classic("editor.exe", "Co", "Ed")
	if !ValidKey(id.ID) {
		t.Fatal("valid key rejected")
	}
	for _, bad := range []string{"", "editor.exe", "../" + id.ID, "z" + id.ID[1:], strings.ToUpper(id.ID), id.ID + "0"} {
		if ValidKey(bad) {
			t.Fatalf("bad key accepted: %q", bad)
		}
	}
}

func TestServeIconHelperProtocolAndBounds(t *testing.T) {
	_, b64 := samplePNG(t, 50, 100, 150)
	id := Classic("editor.exe", "Example", "Editor")
	reqLine, _ := json.Marshal(helperReq{ID: id.ID, Exe: id.Exe, PID: 42, Born: 99})
	var out bytes.Buffer
	code := ServeIconHelper(bytes.NewReader(append(reqLine, '\n')), &out, time.Second, func(want Identity, loc Locator) Artwork {
		if want != id || loc.PID != 42 || loc.Born != 99 {
			t.Errorf("unexpected args: %+v %+v", want, loc)
		}
		return Artwork{Label: "My Editor", Hint: "Editor · Example", PNG: b64}
	})
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	var resp Artwork
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Label != "My Editor" || resp.Hint != "Editor · Example" || resp.PNG != b64 {
		t.Fatalf("unexpected resp %+v", resp)
	}

	// Oversized request line rejected.
	out.Reset()
	tooLong := bytes.Repeat([]byte("a"), maxHelperReqLine+10)
	if c := ServeIconHelper(bytes.NewReader(append(tooLong, '\n')), &out, time.Second, nil); c == 0 {
		t.Fatal("oversized request accepted")
	}
	// Unknown JSON field rejected.
	out.Reset()
	badJSON := `{"id":"` + id.ID + `","exe":"editor.exe","pid":1,"born":1,"extra":1}` + "\n"
	if c := ServeIconHelper(strings.NewReader(badJSON), &out, time.Second, nil); c == 0 {
		t.Fatal("unknown field accepted")
	}
	// Invalid identity rejected.
	out.Reset()
	badID := `{"id":"bad","exe":"editor.exe","pid":1,"born":1}` + "\n"
	if c := ServeIconHelper(strings.NewReader(badID), &out, time.Second, nil); c == 0 {
		t.Fatal("invalid identity accepted")
	}
	// Idle exit with open pipe (no EOF).
	pr, pw := io.Pipe()
	defer pw.Close()
	start := time.Now()
	if c := ServeIconHelper(pr, &out, 80*time.Millisecond, nil); c != 0 {
		t.Fatalf("idle exit code %d", c)
	}
	if time.Since(start) < 60*time.Millisecond {
		t.Fatal("exited too early")
	}
}

// TestHelperSubprocessEntry is spawned by TestIconHelperClientLifecycle below.
func TestHelperSubprocessEntry(t *testing.T) {
	mode := os.Getenv("OHMYTAI_TEST_ICON_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		_, b64 := samplePNG(t, 1, 2, 3)
		code := ServeIconHelper(os.Stdin, os.Stdout, 150*time.Millisecond, func(id Identity, loc Locator) Artwork {
			return Artwork{Label: "HelperApp", Hint: "Product · Maker", PNG: b64}
		})
		os.Exit(code)
	case "hang":
		code := ServeIconHelper(os.Stdin, os.Stdout, 5*time.Second, func(id Identity, loc Locator) Artwork {
			time.Sleep(10 * time.Second)
			return Artwork{}
		})
		os.Exit(code)
	case "badpng":
		_, _ = os.Stdout.WriteString(`{"label":"Bad","png":"not-valid-png"}` + "\n")
		os.Exit(0)
	case "oversize":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("x"), maxHelperRespLine+1024))
		_, _ = os.Stdout.WriteString("\n")
		os.Exit(0)
	case "empty":
		code := ServeIconHelper(os.Stdin, os.Stdout, 150*time.Millisecond, func(id Identity, loc Locator) Artwork {
			return Artwork{}
		})
		os.Exit(code)
	case "fastexit":
		// Read one request, reply, and exit immediately to ensure parent Wait
		// never races with reading buffered bytes from stdout.
		_, b64 := samplePNG(t, 9, 8, 7)
		var buf [maxHelperReqLine]byte
		_, _ = os.Stdin.Read(buf[:])
		out, _ := json.Marshal(Artwork{Label: "FastExit", Hint: "Fast · Maker", PNG: b64})
		_, _ = os.Stdout.Write(append(out, '\n'))
		os.Exit(0)
	}
	os.Exit(2)
}

func newTestHelperClient(t *testing.T, mode string, timeout time.Duration) *IconHelperClient {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := NewIconHelperClient(exe)
	c.args = []string{"-test.run=^TestHelperSubprocessEntry$"}
	c.env = []string{"OHMYTAI_TEST_ICON_HELPER=" + mode}
	c.timeout = timeout
	t.Cleanup(c.Close)
	return c
}

func TestIconHelperClientLifecycle(t *testing.T) {
	id := Classic("editor.exe", "Maker", "Product")
	loc := Locator{PID: 100, Born: 200}

	t.Run("reuse_and_idle_respawn", func(t *testing.T) {
		c := newTestHelperClient(t, "ok", 2*time.Second)
		got1 := c.Read(id, loc)
		if got1.Label != "HelperApp" || got1.Hint != "Product · Maker" || got1.PNG == "" {
			t.Fatalf("first read: %+v", got1)
		}
		c.mu.Lock()
		p1 := c.proc
		c.mu.Unlock()
		if p1 == nil {
			t.Fatal("helper not running")
		}
		// Immediate second call reuses the same process.
		got2 := c.Read(id, loc)
		if got2 != got1 {
			t.Fatalf("second read mismatch: %+v", got2)
		}
		c.mu.Lock()
		p2 := c.proc
		c.mu.Unlock()
		if p2 != p1 {
			t.Fatal("helper was not reused")
		}
		// Wait for idle auto-exit and reaping.
		select {
		case <-p1.done:
		case <-time.After(2 * time.Second):
			t.Fatal("helper did not exit on idle")
		}
		// Next read transparently spawns a fresh helper.
		got3 := c.Read(id, loc)
		if got3 != got1 {
			t.Fatalf("respawn read: %+v", got3)
		}
		c.Close()
		c.mu.Lock()
		still := c.proc
		c.mu.Unlock()
		if still != nil {
			t.Fatal("proc not cleared after Close")
		}
	})

	t.Run("timeout_kills_hung_helper", func(t *testing.T) {
		c := newTestHelperClient(t, "hang", 150*time.Millisecond)
		start := time.Now()
		got, transient := c.ReadWithStatus(id, loc)
		if got != (Artwork{}) || !transient {
			t.Fatalf("expected empty transient on timeout, got %+v transient=%v", got, transient)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("timeout took too long: %v", elapsed)
		}
		c.mu.Lock()
		still := c.proc
		c.mu.Unlock()
		if still != nil {
			t.Fatal("hung helper not killed")
		}
	})

	t.Run("normal_empty_is_not_transient", func(t *testing.T) {
		c := newTestHelperClient(t, "empty", 2*time.Second)
		got, transient := c.ReadWithStatus(id, loc)
		if got != (Artwork{}) || transient {
			t.Fatalf("expected non-transient empty, got %+v transient=%v", got, transient)
		}
		c.Close()
		if got, transient := c.ReadWithStatus(id, loc); got != (Artwork{}) || !transient {
			t.Fatalf("expected transient after Close, got %+v transient=%v", got, transient)
		}
	})

	t.Run("rejects_bad_png_and_oversized_response", func(t *testing.T) {
		for _, mode := range []string{"badpng", "oversize"} {
			c := newTestHelperClient(t, mode, 2*time.Second)
			if got, transient := c.ReadWithStatus(id, loc); got != (Artwork{}) || transient {
				t.Fatalf("%s: expected non-transient empty, got %+v transient=%v", mode, got, transient)
			}
		}
	})

	t.Run("fast_exit_and_consecutive_reads", func(t *testing.T) {
		// Repeated fast-exiting children must deliver buffered stdout without
		// racing with the background cmd.Wait reaper.
		cFast := newTestHelperClient(t, "fastexit", 2*time.Second)
		for i := range 5 {
			got := cFast.Read(id, loc)
			if got.Label != "FastExit" || got.Hint != "Fast · Maker" || got.PNG == "" {
				t.Fatalf("fastexit round %d: %+v", i, got)
			}
		}
		// Many consecutive reads on one warm helper.
		cWarm := newTestHelperClient(t, "ok", 2*time.Second)
		for i := range 20 {
			got := cWarm.Read(id, loc)
			if got.Label != "HelperApp" || got.PNG == "" {
				t.Fatalf("consecutive round %d: %+v", i, got)
			}
		}
	})
}
