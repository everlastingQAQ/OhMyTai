package supervisor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ohmytai/desktop/internal/settings"
)

func TestUnknownPreviousExitForcesPause(t *testing.T) {
	for _, kind := range []string{"missing", "malformed", "pending", "duplicate", "unproven_close", "write", "source", "foreign", "bad_counts", "ok_with_loss"} {
		t.Run(kind, func(t *testing.T) {
			r := newRig(t, "", nil)
			writeSettings(t, r.dir, false)
			d := r.deps()
			path := filepath.Join(d.State.Dir, "last-exit.json")
			var err error
			switch kind {
			case "missing":
				err = os.Remove(path)
			case "malformed":
				err = os.WriteFile(path, []byte("{"), 0600)
			case "duplicate":
				err = os.WriteFile(path, []byte(`{"at":"2026-01-01T00:00:00Z","code":0,"reason":"ok","settingsUnsaved":true,"settingsUnsaved":false}`), 0600)
			case "pending":
				err = d.State.WriteLastExit(settings.LastExit{Code: -1, Reason: "write_pending", At: at.Format(time.RFC3339)})
			case "write":
				err = d.State.WriteLastExit(settings.LastExit{Code: 10, Reason: "write_failed", Lost: 2, Unconfirmed: 4, At: at.Format(time.RFC3339)})
			case "source":
				err = d.State.WriteLastExit(settings.LastExit{Code: 11, Reason: "source_failed", At: at.Format(time.RFC3339)})
			case "foreign":
				err = d.State.WriteLastExit(settings.LastExit{Code: 0, Reason: "unexpected raw message", At: at.Format(time.RFC3339)})
			case "bad_counts":
				err = d.State.WriteLastExit(settings.LastExit{Code: 0, Reason: "ok", Skipped: -1, At: at.Format(time.RFC3339)})
			case "ok_with_loss":
				err = d.State.WriteLastExit(settings.LastExit{Code: 0, Reason: "ok", Lost: 1, At: at.Format(time.RFC3339)})
			case "unproven_close":
				err = d.State.WriteLastExit(settings.LastExit{Code: 12, Reason: "close_failed", At: at.Format(time.RFC3339)})
			}
			if err != nil {
				t.Fatal(err)
			}
			s := r.run(d)
			st := r.waitPhase(Recording, Paused)
			s.Stop()
			if _, ok := r.waitResult(5 * time.Second); !ok {
				t.Fatal("stop timeout")
			}
			if st.Phase != Paused || !st.Unclean || !st.Paused {
				t.Fatal(st)
			}
			if kind == "write" && (st.LastExit == nil || *st.LastExit != "write_failed" || st.LastLost != 2 || st.LastUnconfirmed != 4) {
				t.Fatal("missing previous counts", st)
			}
			if (kind == "foreign" || kind == "bad_counts") && st.LastExit != nil {
				t.Fatal("invalid evidence exposed", st)
			}
			lr, err := d.Settings.Load()
			if err != nil || !lr.Settings.Paused {
				t.Fatal(lr, err)
			}
		})
	}
}

func TestSettingsIOFailurePreservesPriorRun(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	d := r.deps()
	if err := d.State.WriteMarker(settings.RunMarker{Since: "previous"}); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(d.State.Dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	prev, marker := read("last-exit.json"), read("running.json")
	d.Settings.Path = r.dir
	s := r.run(d)
	if st := r.waitPhase(StorageError); st.Code != "settings_io" {
		t.Fatal(st)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok || r.lock.rels.Load() != 1 {
		t.Fatal("lock not released")
	}
	if prev != read("last-exit.json") || marker != read("running.json") {
		t.Fatal("replaced prior evidence")
	}
	if r.opens.Load() != 0 || r.starts.Load() != 0 {
		t.Fatal("started with unreadable settings")
	}
}
