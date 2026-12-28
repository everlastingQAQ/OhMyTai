//go:build devbridge

// Command devbridge is a development and test tool, never shipped: it runs
// the real background composition (supervisor, host API, a real temporary
// Store and V2 reads) with a synthetic observation source and in-memory
// pipes, keeps a uilink connection like the window process does, and
// serves the built frontend with a /wails/runtime.js stand-in that maps
// Call.ByName and Events.On to HTTP and server-sent events. It lets a
// browser drive the unmodified desktop.html against the real host API on
// Linux. Only synthetic data; listens on 127.0.0.1 only.
//
//	go run -tags devbridge ./cmd/devbridge -dist ../frontend/dist -data /tmp/x -addr 127.0.0.1:5321
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector"
	"ohmytai/backend/collector/observe"
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/bg"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/supervisor"
	"ohmytai/desktop/internal/uilink"
	"ohmytai/desktop/internal/uiproc"
	"ohmytai/desktop/internal/zone"
)

type feed struct {
	in     chan observe.Sample
	store  *activity.Store
	config collector.Config
}

func (f *feed) Run(ctx context.Context, sink observe.Sink) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case p := <-f.in:
			gate := sink.Gate()
			fixture := fixtures[p.App]
			p.App = ""
			if !gate.Paused && fixture.pid > 0 {
				fg := collector.Foreground{Executable: fixture.id.Exe}
				fg.PID, fg.Born = fixture.pid, uint64(fixture.pid)*10
				p.App = f.config.Match(f.store, fg)
			}
			if !sink.Submit(gate, p) {
				return ctx.Err()
			}
		}
	}
}

type proc struct{ exit chan int }

func (p *proc) PID() uint32        { return 0 }
func (p *proc) Wait() (int, error) { return <-p.exit, nil }
func (p *proc) Kill() error {
	select {
	case p.exit <- 1:
	default:
	}
	return nil
}

type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func (h *hub) send(kind string, data any) {
	b, _ := json.Marshal(map[string]any{"kind": kind, "data": data})
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- b:
		default:
		}
	}
}

func main() {
	dist := flag.String("dist", "../frontend/dist", "built frontend")
	data := flag.String("data", "", "data directory (temporary)")
	addr := flag.String("addr", "127.0.0.1:5321", "listen address (loopback only)")
	tz := flag.String("zone", "Asia/Shanghai", "host time zone")
	seed := flag.Int("seed-consent-days", 0, "if >0 and no settings exist: consent given this many days ago with Editor and Chat")
	settled := flag.String("settled", "", "settled notice kind (first or update)")
	history := flag.String("history", "", "JSON file of records to put into the database first")
	webHelper := flag.String("web-helper", "", "Linux build of cmd/browserhost: record websites from a real browser; the foreground is set with /bridge/front")
	chromeProfile := flag.String("chrome-profile", "", "user data directory of the Chromium that stands for Chrome")
	edgeProfile := flag.String("edge-profile", "", "the same for Edge")
	system := flag.String("system-language", "zh-CN", "the display language of the Windows stood in for")
	flag.Parse()
	if *data == "" {
		log.Fatal("-data is required")
	}
	loc, err := time.LoadLocation(*tz)
	if err != nil {
		log.Fatal(err)
	}
	layout := paths.In(*data)
	if *seed > 0 {
		if _, err := os.Stat(layout.Settings); err != nil {
			set := settings.Default()
			set.Mode = settings.Selected
			set.Consent = settings.Consent{Granted: true, At: time.Now().AddDate(0, 0, -*seed).UTC().Format(time.RFC3339), TextVersion: settings.ConsentTextVersion}
			set.Paused = false
			set.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "Work"}, {Exe: "chat.exe", Name: "Chat", Category: "Communication"}}
			if *webHelper != "" {
				set.Apps = append(set.Apps, settings.App{Exe: "chrome.exe", Name: "Browser"})
			}
			if err := paths.Ensure(layout, ""); err != nil {
				log.Fatal(err)
			}
			// A synthetic, clean prior run. Missing exit evidence counts as unproven.
			if err := (settings.State{Dir: layout.State}).WriteLastExit(settings.LastExit{Reason: "ok", At: set.Consent.At}); err != nil {
				log.Fatal(err)
			}
			if _, err := (&settings.Store{Path: layout.Settings}).Save(set); err != nil {
				log.Fatal(err)
			}
		}
	}
	if *history != "" {
		if err := paths.Ensure(layout, ""); err != nil {
			log.Fatal(err)
		}
		if err := seedHistory(layout.DB, *history); err != nil {
			log.Fatal(err)
		}
	}
	samples := make(chan observe.Sample, 1<<16)
	uiL, ctlL := ipc.NewMemListener(), ipc.NewMemListener()
	hostCh := make(chan *bg.Host, 1)
	spawned := make(chan struct{}, 8)
	t := supervisor.DefaultTimings()
	t.StandbyRetry = 2 * time.Second
	front := &foreground{changed: make(chan struct{}, 1)}
	var parts *bg.Web
	inspect := inspectFixture
	start := func(ctx context.Context, st *activity.Store, cfg collector.Config) (*collector.Session, error) {
		return collector.StartSource(ctx, st, &feed{in: samples, store: st, config: cfg}, cfg.Paused)
	}
	if *webHelper != "" {
		parts, err = web(*data, *webHelper, profiles{"chrome": *chromeProfile, "edge": *edgeProfile})
		if err != nil {
			log.Fatal(err)
		}
		start = front.start
		// A real browser has a real process number.
		inspect = func(p appid.Process) (appid.Identity, appid.Locator) {
			if p.Exe == "chrome.exe" {
				return fixtures["Browser"].id, p.Locator
			}
			return inspectFixture(p)
		}
	}
	go func() {
		code := bg.Run(bg.Options{
			Build: "devbridge", FromUser: true, Settled: *settled, Layout: &layout, Zone: zone.Fixed(loc),
			Start:       start,
			Web:         parts,
			Inspect:     inspect,
			ReadArtwork: artworkFixture,
			Listen: func(kind string) (ipc.Listener, error) {
				if kind == ipc.PipeUI {
					return uiL, nil
				}
				return ctlL, nil
			},
			// The "window process" is this bridge's link: it connects once the
			// background has started it, like --ui does.
			Spawn:          func() (uiproc.Proc, error) { spawned <- struct{}{}; return &proc{exit: make(chan int, 1)}, nil },
			WebView2:       func() bool { return true },
			SystemLanguage: func() string { return *system },
			Ready:          func(h *bg.Host) { hostCh <- h },
			Timings:        t,
		})
		log.Printf("background exited with code %d", code)
		os.Exit(code)
	}()
	host := <-hostCh
	<-spawned

	h := &hub{subs: map[chan []byte]struct{}{}}
	var connMu sync.Mutex
	var last ipc.Conn
	link := uilink.New(uilink.Deps{
		Build: "devbridge",
		Dial: func(time.Duration) (ipc.Conn, error) {
			c, err := uiL.Dial()
			if err == nil {
				connMu.Lock()
				last = c
				connMu.Unlock()
			}
			return c, err
		},
		BgExists: func() bool { return true },
		OnEvent:  func(ev uilink.Event) { h.send("evt", ev) },
		OnConn:   func(i uilink.ConnInfo) { h.send("conn", i) },
		Backoff:  []time.Duration{300 * time.Millisecond, time.Second},
	})
	if err := link.Start(5 * time.Second); err != nil {
		log.Fatal(err)
	}

	var tick uint64 = 1_000_000
	var tickMu sync.Mutex
	var pick int
	var pickMu sync.Mutex

	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("POST /bridge/call", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Ref    uilink.Ref      `json:"ref"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		res, e := link.CallFor(r.Context(), q.Method, q.Params, q.Ref)
		writeJSON(w, map[string]any{"epoch": q.Ref.Epoch, "generation": q.Ref.Generation, "result": res, "error": e})
	})
	mux.HandleFunc("GET /bridge/conn", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, link.Info()) })
	mux.HandleFunc("POST /bridge/reconnect", func(w http.ResponseWriter, r *http.Request) { link.Retry(); writeJSON(w, nil) })
	mux.HandleFunc("POST /bridge/start", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, false) })
	mux.HandleFunc("POST /bridge/pick", func(w http.ResponseWriter, r *http.Request) {
		pickMu.Lock()
		apps := fixtureChoices(host.Sup.Status().Language, "Portable", "Editor", "Chat", "Preview")
		a := apps[pick%len(apps)]
		pick++
		pickMu.Unlock()
		writeJSON(w, a)
	})
	mux.HandleFunc("POST /bridge/list", func(w http.ResponseWriter, r *http.Request) {
		var source string
		_ = json.NewDecoder(r.Body).Decode(&source)
		switch source {
		case "running":
			writeJSON(w, fixtureChoices(host.Sup.Status().Language, "Editor", "Chat", "Private", "Browser"))
		case "system":
			writeJSON(w, fixtureChoices(host.Sup.Status().Language, "Code", "WeChat", "Browser", "Settings", "Private", "One", "Two", "Preview"))
		default:
			http.Error(w, "invalid source", 400)
		}
	})
	// What the window would have done to its title bar, told again to the tests.
	var light [][2]any
	var lightMu sync.Mutex
	mux.HandleFunc("POST /bridge/light", func(w http.ResponseWriter, r *http.Request) {
		var q [2]any
		_ = json.NewDecoder(r.Body).Decode(&q)
		lightMu.Lock()
		light = append(light, q)
		lightMu.Unlock()
		writeJSON(w, nil)
	})
	mux.HandleFunc("GET /bridge/light", func(w http.ResponseWriter, r *http.Request) {
		lightMu.Lock()
		defer lightMu.Unlock()
		writeJSON(w, light)
	})
	// The window would keep the look in look.json; the tests only ask what it was told.
	var look []json.RawMessage
	var lookMu sync.Mutex
	mux.HandleFunc("POST /bridge/look", func(w http.ResponseWriter, r *http.Request) {
		var q json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&q)
		lookMu.Lock()
		look = append(look, q)
		lookMu.Unlock()
		// Kept as the window keeps it, so that a backup holds it.
		var file map[string]any
		if json.Unmarshal(q, &file) == nil && file != nil {
			file["version"] = 1
			b, err := json.Marshal(file)
			if err == nil {
				err = os.WriteFile(layout.Look, b, 0o600)
			}
			writeJSON(w, err == nil)
			return
		}
		writeJSON(w, false)
	})
	mux.HandleFunc("GET /bridge/saved-look", func(w http.ResponseWriter, r *http.Request) {
		var file map[string]any
		b, err := os.ReadFile(layout.Look)
		if err != nil || json.Unmarshal(b, &file) != nil {
			writeJSON(w, nil)
			return
		}
		delete(file, "version")
		writeJSON(w, file)
	})
	// The window's save and open dialogs: they pick what the test chose last,
	// once, and nothing otherwise.
	var chosen string
	var chosenMu sync.Mutex
	mux.HandleFunc("POST /bridge/choose", func(w http.ResponseWriter, r *http.Request) {
		var path string
		_ = json.NewDecoder(r.Body).Decode(&path)
		chosenMu.Lock()
		chosen = path
		chosenMu.Unlock()
		writeJSON(w, nil)
	})
	mux.HandleFunc("POST /bridge/data", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Ref    uilink.Ref        `json:"ref"`
			Method string            `json:"method"`
			Params map[string]string `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		res, e := link.Picked(r.Context(), q.Method, q.Params, q.Ref, func() string {
			chosenMu.Lock()
			defer chosenMu.Unlock()
			path := chosen
			chosen = ""
			return path
		})
		if res == nil && e == nil {
			writeJSON(w, nil)
			return
		}
		writeJSON(w, map[string]any{"epoch": q.Ref.Epoch, "generation": q.Ref.Generation, "result": res, "error": e})
	})
	mux.HandleFunc("GET /bridge/look", func(w http.ResponseWriter, r *http.Request) {
		lookMu.Lock()
		defer lookMu.Unlock()
		writeJSON(w, look)
	})
	mux.HandleFunc("GET /bridge/about", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"build": "0.2.0+devbridge0000", "hasDataDir": true, "os": "windows/amd64"})
	})
	mux.HandleFunc("POST /bridge/open-data-dir", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, true)
	})
	mux.HandleFunc("POST /bridge/open-link", func(w http.ResponseWriter, r *http.Request) {
		var key string
		_ = json.NewDecoder(r.Body).Decode(&key)
		writeJSON(w, key == "repo" || key == "releases")
	})
	// test controls
	front.serve(mux)
	mux.HandleFunc("POST /bridge/feed", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			App     string `json:"app"`
			Seconds int    `json:"seconds"`
			EndAgo  int    `json:"endAgo"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		if _, ok := fixtures[q.App]; !ok || q.Seconds < 1 || q.Seconds > 10000 || host.Sup.Status().Phase != supervisor.Recording {
			writeJSON(w, false)
			return
		}
		end := time.Now().Add(-time.Duration(q.EndAgo) * time.Second).Truncate(time.Second)
		tickMu.Lock()
		for i := -1; i <= q.Seconds; i++ {
			tick += 1000
			samples <- observe.Sample{At: end.Add(time.Duration(i-q.Seconds) * time.Second), Tick: tick, Input: uint32(tick), App: q.App}
			// A real source delivers one sample a second; pace bursts so the
			// writer's bounded pending queue is not overrun (that would be
			// counted as lost, correctly, and end the session with ErrWrite).
			if (i+2)%240 == 0 {
				for wait := 0; wait < 200 && (len(samples) > 0 || host.Sup.Status().Write.Pending > 600); wait++ {
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
		tickMu.Unlock()
		writeJSON(w, nil)
	})
	mux.HandleFunc("POST /bridge/drop", func(w http.ResponseWriter, r *http.Request) {
		connMu.Lock()
		c := last
		connMu.Unlock()
		if c != nil {
			_ = c.Close()
		}
		writeJSON(w, nil)
	})
	panelRoutes(mux, h, writeJSON)
	mux.HandleFunc("POST /bridge/tray-pause", func(w http.ResponseWriter, r *http.Request) {
		var choice string
		_ = json.NewDecoder(r.Body).Decode(&choice)
		st := host.Sup.Status()
		var e *ipc.Error
		if choice != "" {
			_, e = host.Sup.PauseFor(pause.Choice(choice), st.CaptureRev)
		} else {
			_, e = host.Sup.SetPaused(!st.Paused, st.CaptureRev)
		}
		writeJSON(w, e)
	})
	mux.HandleFunc("POST /bridge/exit", func(w http.ResponseWriter, r *http.Request) { host.Sup.Stop(); writeJSON(w, nil) })
	mux.HandleFunc("GET /bridge/status", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, host.Sup.Status()) })
	mux.HandleFunc("GET /bridge/events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no stream", 500)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		c := make(chan []byte, 256)
		h.mu.Lock()
		h.subs[c] = struct{}{}
		h.mu.Unlock()
		defer func() { h.mu.Lock(); delete(h.subs, c); h.mu.Unlock() }()
		fmt.Fprint(w, ": open\n\n")
		fl.Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case b := <-c:
				fmt.Fprintf(w, "data: %s\n\n", b)
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("GET /wails/runtime.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, shim)
	})
	mux.Handle("/", http.FileServer(http.Dir(*dist)))
	log.Printf("devbridge on http://%s/desktop.html (data %s)", *addr, *data)
	srv := &http.Server{Addr: *addr, Handler: mux}
	log.Fatal(srv.ListenAndServe())
}

// shim stands in for Wails's /wails/runtime.js: the same Call.ByName and
// Events.On surface the desktop adapter uses, over the bridge endpoints.
const shim = `
const FQN = 'ohmytai/desktop/internal/ui.HostService.';
const post = async (path, body) => (await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body ?? null) })).json();
const listeners = new Map();
let es = null;
function stream() {
  if (es) return;
  es = new EventSource('/bridge/events');
  es.onmessage = (m) => {
    const x = JSON.parse(m.data);
    const name = 'ohmytai:' + x.kind;
    for (const cb of listeners.get(name) ?? []) cb({ name, data: x.data });
  };
}
export const Call = {
  ByName(name, ...args) {
    if (!name.startsWith(FQN)) return Promise.reject(new Error('unknown service'));
    const m = name.slice(FQN.length);
    switch (m) {
      case 'Call': {
        const ac = new AbortController();
        const p = fetch('/bridge/call', { method: 'POST', signal: ac.signal,
          body: JSON.stringify({ method: args[0], params: args[1] ?? {}, ref: args[2] }) }).then((r) => r.json());
        p.cancel = () => ac.abort();
        return p;
      }
      case 'Connection': return fetch('/bridge/conn').then((r) => r.json());
      case 'PickApp': return post('/bridge/pick');
      case 'ListApps': return post('/bridge/list', args[0]);
      case 'StartBackground': return post('/bridge/start');
      case 'Reconnect': return post('/bridge/reconnect');
      case 'Light': return post('/bridge/light', args);
      case 'SetLook': return post('/bridge/look', args[0]);
      case 'SavedLook': return fetch('/bridge/saved-look').then((r) => r.json());
      case 'Backup': return post('/bridge/data', { method: 'data.backup', ref: args[0] });
      case 'ExportCSV': return post('/bridge/data', { method: 'data.export', params: { kind: args[0], from: args[1], to: args[2] }, ref: args[3] });
      case 'ChooseBackup': return post('/bridge/data', { method: 'data.inspect', ref: args[0] });
      case 'About': return fetch('/bridge/about').then((r) => r.json());
      case 'OpenDataDir': return post('/bridge/open-data-dir');
      case 'OpenLink': return post('/bridge/open-link', args[0]);
      case 'PanelDrawn': return post('/bridge/panel', { drawn: args[0] });
      case 'PanelClose': return post('/bridge/panel', { close: true });
      case 'PanelMain': return post('/bridge/panel', { main: true });
    }
    return Promise.reject(new Error('unknown method'));
  },
};
export const Events = {
  On(name, cb) {
    stream();
    if (!listeners.has(name)) listeners.set(name, new Set());
    listeners.get(name).add(cb);
    return () => listeners.get(name).delete(cb);
  },
};
`
