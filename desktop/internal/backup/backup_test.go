package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/desktop/internal/outfile"
	"ohmytai/desktop/internal/settings"
	"ohmytai/desktop/internal/testlimit"
)

var when = time.Date(2026, 12, 24, 10, 15, 0, 0, time.UTC)

// profile is a data directory with n recorded intervals.
func profile(t *testing.T, n int) Files {
	t.Helper()
	dir := t.TempDir()
	f := Files{Database: filepath.Join(dir, Database), Settings: filepath.Join(dir, Settings), Categories: filepath.Join(dir, Categories),
		Names: filepath.Join(dir, Names), Look: filepath.Join(dir, Look)}
	st, err := activity.Open(f.Database, activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	var batch []activity.Event
	for i := range n {
		at := start.Add(time.Duration(i) * 20 * time.Second)
		batch = append(batch, activity.Event{Start: at, End: at.Add(10 * time.Second), App: "Editor", State: activity.Active})
		if len(batch) == 500 || i == n-1 {
			if err := st.Record(t.Context(), batch...); err != nil {
				t.Fatal(err)
			}
			batch = batch[:0]
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	s := settings.Default()
	s.Apps = []settings.App{{Exe: "editor.exe", Name: "Editor", Category: "k00000001", Policy: "Standard", Source: "user"}}
	s.Categories = []settings.Category{{ID: "k00000001", Name: "写代码", Colour: "teal"}, {ID: "Other", Name: "其他", Colour: "grey"}}
	if _, err := (&settings.Store{Path: f.Settings}).Save(s); err != nil {
		t.Fatal(err)
	}
	put(t, f.Look, []byte(`{"version":1,"mode":"night","day":{"hue":1,"rich":2,"pane":"#000000"},"night":{"hue":3,"rich":4,"pane":"#000000"}}`))
	return f
}

func put(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func written(t *testing.T, src Files) (string, Manifest) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "copy"+Extension)
	m, err := Write(t.Context(), path, src, when)
	if err != nil {
		t.Fatal(err)
	}
	return path, m
}

func TestRoundTrip(t *testing.T) {
	for _, n := range []int{0, 2000} {
		src := profile(t, n)
		path, m := written(t, src)
		if m.Rows != int64(n) || m.Format != Format || (n == 0) != (m.Last == 0) {
			t.Fatal(m)
		}
		dir := t.TempDir()
		got, err := Extract(t.Context(), path, dir)
		if err != nil || got.Rows != m.Rows || got.First != m.First || got.Last != m.Last {
			t.Fatal(got, err)
		}
		for name, from := range map[string]string{Database: src.Database, Settings: src.Settings, Categories: src.Categories, Look: src.Look} {
			if !bytes.Equal(get(t, filepath.Join(dir, name)), get(t, from)) {
				t.Fatal(name, "differs")
			}
		}
	}
	// Without categories and look, or with a look nobody can use, there are
	// none in the backup.
	src := profile(t, 1)
	for _, spoil := range []func(){
		func() { src.Categories, src.Look = "", "" },
		func() { put(t, src.Look, []byte("not json")) },
		func() { put(t, src.Look, make([]byte, maxLook+1)) },
	} {
		spare := src
		spoil()
		path, m := written(t, src)
		if slices.ContainsFunc(m.Files, func(e Entry) bool { return e.Name == Look }) {
			t.Fatal(m.Files)
		}
		if _, err := Extract(t.Context(), path, t.TempDir()); err != nil && !errors.Is(err, ErrDamaged) {
			t.Fatal(err)
		}
		src = spare
	}
}

func TestWriteRefusesWhatCouldNotBeRestored(t *testing.T) {
	src := profile(t, 10)
	target := filepath.Join(t.TempDir(), "x"+Extension)
	put(t, target, []byte("kept"))
	broken := src
	broken.Settings = filepath.Join(t.TempDir(), Settings)
	put(t, broken.Settings, []byte("{}"))
	if _, err := Write(t.Context(), target, broken, when); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
	broken = src
	broken.Database = src.Look
	if _, err := Write(t.Context(), target, broken, when); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Write(cancelled, target, src, when); err == nil {
		t.Fatal("written after cancel")
	}
	if string(get(t, target)) != "kept" {
		t.Fatal("the existing file changed")
	}
	// An existing file is replaced only by a whole backup.
	if _, err := Write(t.Context(), target, src, when); err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(t.Context(), target, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	// A target that cannot take the name.
	taken := filepath.Join(t.TempDir(), "taken")
	if err := os.Mkdir(taken, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(t.Context(), taken, src, when); err == nil {
		t.Fatal("replaced a directory")
	}
	for _, dir := range []string{filepath.Dir(target), filepath.Dir(taken)} {
		if left, _ := filepath.Glob(filepath.Join(dir, ".ohmytai-*")); len(left) != 0 {
			t.Fatal("left", left)
		}
	}
}

type file struct {
	name string
	body []byte
}

// rebuild writes an archive with the entries of the backup, changed by edit.
func rebuild(t *testing.T, path string, edit func([]file) []file) string {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var files []file
	for _, e := range z.File {
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file{e.Name, b})
	}
	out := filepath.Join(t.TempDir(), "edited"+Extension)
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	for _, v := range edit(files) {
		e, err := w.Create(v.name)
		if err != nil {
			t.Fatal(err)
		}
		e.Write(v.body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out
}

func manifestOf(t *testing.T, edit func(m map[string]any)) func([]file) []file {
	return func(files []file) []file {
		for i := range files {
			if files[i].name != manifest {
				continue
			}
			var m map[string]any
			if err := json.Unmarshal(files[i].body, &m); err != nil {
				t.Fatal(err)
			}
			edit(m)
			files[i].body, _ = json.Marshal(m)
		}
		return files
	}
}

func refused(t *testing.T, name, path string, want error) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "in")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := Extract(t.Context(), path, dir)
	if !errors.Is(err, want) {
		t.Fatal(name, err)
	}
	// Nothing lands outside the directory given.
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatal(name, "wrote outside", entries)
	}
}

func TestRefused(t *testing.T) {
	good, _ := written(t, profile(t, 3000))
	same := func(f []file) []file { return f }
	if _, err := Extract(t.Context(), rebuild(t, good, same), t.TempDir()); err != nil {
		t.Fatal("the rebuilt original", err)
	}
	for name, c := range map[string]struct {
		edit func([]file) []file
		want error
	}{
		"newer version":    {manifestOf(t, func(m map[string]any) { m["version"] = 5; m["more"] = 1 }), ErrNewer},
		"newer schema":     {manifestOf(t, func(m map[string]any) { m["schema"] = 2 }), ErrNewer},
		"other format":     {manifestOf(t, func(m map[string]any) { m["format"] = "else" }), ErrForeign},
		"version 0":        {manifestOf(t, func(m map[string]any) { m["version"] = 0 }), ErrDamaged},
		"extra field":      {manifestOf(t, func(m map[string]any) { m["more"] = 1 }), ErrDamaged},
		"wrong rows":       {manifestOf(t, func(m map[string]any) { m["rows"] = 1 }), ErrDamaged},
		"wrong hash":       {manifestOf(t, func(m map[string]any) { m["files"].([]any)[1].(map[string]any)["sha256"] = "00" }), ErrDamaged},
		"wrong size":       {manifestOf(t, func(m map[string]any) { m["files"].([]any)[1].(map[string]any)["size"] = 3 }), ErrDamaged},
		"huge entry":       {manifestOf(t, func(m map[string]any) { m["files"].([]any)[1].(map[string]any)["size"] = maxJSON + 1 }), ErrTooLarge},
		"listed twice":     {manifestOf(t, func(m map[string]any) { f := m["files"].([]any); f[2] = f[1] }), ErrDamaged},
		"no manifest":      {func(f []file) []file { return f[:len(f)-1] }, ErrDamaged},
		"no settings":      {func(f []file) []file { return slices.DeleteFunc(f, func(v file) bool { return v.name == Settings }) }, ErrDamaged},
		"changed settings": {func(f []file) []file { f[1].body = append(f[1].body, ' '); return f }, ErrDamaged},
		"changed database": {func(f []file) []file { f[0].body[len(f[0].body)-1] ^= 1; return f }, ErrDamaged},
		"not first":        {func(f []file) []file { f[0], f[1] = f[1], f[0]; return f }, ErrForeign},
		"extra entry":      {func(f []file) []file { return append(f, file{"state/last-exit.json", nil}) }, ErrForeign},
		"climbing name":    {func(f []file) []file { f[2].name = "../categories.json"; return f }, ErrForeign},
		"absolute name":    {func(f []file) []file { f[2].name = "/tmp/categories.json"; return f }, ErrForeign},
		"backslash name":   {func(f []file) []file { f[2].name = `..\categories.json`; return f }, ErrForeign},
		"other case":       {func(f []file) []file { f[2].name = "Categories.json"; return f }, ErrForeign},
		"directory":        {func(f []file) []file { f[2] = file{"categories.json/", nil}; return f }, ErrForeign},
		"twice":            {func(f []file) []file { return append(f[:3], f[2]) }, ErrForeign},
		"too many":         {func(f []file) []file { return append(f, f[1], f[1], f[1]) }, ErrForeign},
	} {
		refused(t, name, rebuild(t, good, c.edit), c.want)
	}

	// A database that is not one of ours, correctly listed.
	other := rebuild(t, good, func(files []file) []file {
		files[0].body = bytes.Repeat([]byte{7}, 8192)
		return files
	})
	refused(t, "foreign database", other, ErrDamaged)

	b := get(t, good)
	path := filepath.Join(t.TempDir(), "cut"+Extension)
	for _, size := range []int{len(b) - 1, len(b) / 2, 100, 45} {
		put(t, path, b[:size])
		refused(t, "truncated", path, ErrDamaged)
	}
	put(t, path, b[:10])
	refused(t, "stub", path, ErrForeign)
	put(t, path, []byte(strings.Repeat("text\n", 100)))
	refused(t, "text", path, ErrForeign)
	put(t, path, nil)
	refused(t, "empty", path, ErrForeign)
	put(t, path, append(bytes.Clone(b), 0))
	refused(t, "appended", path, ErrDamaged)
	// A flipped bit anywhere is found, or changes nothing that is restored.
	want := map[string][]byte{}
	dir := t.TempDir()
	if _, err := Extract(t.Context(), good, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{Database, Settings, Categories, Look} {
		want[name] = get(t, filepath.Join(dir, name))
	}
	for at := 0; at < len(b); at += len(b)/97 + 1 {
		c := bytes.Clone(b)
		c[at] ^= 0x10
		put(t, path, c)
		out := t.TempDir()
		if _, err := Extract(t.Context(), path, out); err != nil {
			continue
		}
		for name, v := range want {
			if !bytes.Equal(get(t, filepath.Join(out, name)), v) {
				t.Fatal("damage at", at, "went unnoticed in", name)
			}
		}
	}
	huge := filepath.Join(t.TempDir(), "huge")
	f, err := os.Create(huge)
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(maxArchive + 1)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	refused(t, "oversized", huge, ErrTooLarge)
}

func TestSafety(t *testing.T) {
	live := profile(t, 50)
	dir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(filepath.Join(dir, ".snapshot-left"), 0o700); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "my own"+Extension)
	put(t, mine, []byte("kept"))
	names := func() (out []string) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			out = append(out, e.Name())
		}
		return
	}
	at := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	more := func() {
		st, err := activity.Open(live.Database, activity.Rules{Apps: map[string]activity.Rule{"Editor": {}}})
		if err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Hour)
		if err := st.Record(t.Context(), activity.Event{Start: at, End: at.Add(time.Second), App: "Editor", State: activity.Active}); err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
	safety := func(now time.Time) string {
		t.Helper()
		path, err := Safety(t.Context(), live, dir, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Extract(t.Context(), path, t.TempDir()); err != nil {
			t.Fatal(err)
		}
		return filepath.Base(path)
	}
	// The same data again makes no other copy, though the settings were saved
	// again and the database is another copy of the same rows.
	first := safety(when)
	st := &settings.Store{Path: live.Settings, Categories: live.Categories}
	loaded, err := st.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(loaded.Settings); err != nil {
		t.Fatal(err)
	}
	copied := live
	copied.Database = filepath.Join(t.TempDir(), Database)
	if err := activity.SnapshotFile(live.Database, copied.Database); err != nil {
		t.Fatal(err)
	}
	live.Database = copied.Database
	for i := range 3 {
		if got := safety(when.Add(time.Duration(i+1) * time.Hour)); got != first {
			t.Fatal(got, first, names())
		}
	}
	if got := names(); len(got) != 2 {
		t.Fatal(got)
	}
	// Changed data, look or settings does. Nothing is dropped until Prune.
	var made = []string{first}
	for i := range 5 {
		switch i {
		case 4:
			put(t, live.Names, []byte(`{"version":1,"names":{"Editor":"Work"},"merges":[]}`))
		case 2:
			put(t, live.Look, []byte(`{"version":1,"mode":"day"}`))
		case 3:
			s := loaded.Settings
			s.Paused = !s.Paused
			if _, err := st.Save(s); err != nil {
				t.Fatal(err)
			}
		default:
			more()
		}
		made = append(made, safety(when.Add(time.Duration(i+4)*time.Hour)))
	}
	if got, want := names(), append(slices.Clone(made), "my own"+Extension); !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
	Prune(filepath.Join(dir, made[5]))
	if got, want := names(), append(slices.Clone(made[3:]), "my own"+Extension); !slices.Equal(got, want) {
		t.Fatal(got, want)
	}
	// The clock went back: the new one stays all the same.
	more()
	old := safety(when.AddDate(-1, 0, 0))
	Prune(filepath.Join(dir, old))
	if got := names(); !slices.Contains(got, old) || len(got) != 4 || slices.Contains(got, made[3]) {
		t.Fatal(got)
	}
	// Nothing recorded yet.
	fresh := live
	fresh.Database = filepath.Join(t.TempDir(), Database)
	path, err := Safety(t.Context(), fresh, dir, when)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := Extract(t.Context(), path, t.TempDir()); err != nil || m.Rows != 0 {
		t.Fatal(m, err)
	}
	if _, err := os.Lstat(fresh.Database); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("made a database", err)
	}
	// A database that cannot be read is not silently left out, and costs none
	// of the earlier backups.
	before := names()
	put(t, live.Database, []byte("broken"))
	if _, err := Safety(t.Context(), live, dir, when); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
	if !slices.Equal(names(), before) {
		t.Fatal(names(), before)
	}
}

func TestFullDisk(t *testing.T) {
	testlimit.Run(t, func(t *testing.T, full func(uint64)) {
		src := profile(t, 4000)
		good, _ := written(t, src)
		// A backup whose database unpacks to more than there is room for.
		wide := rebuild(t, good, func(files []file) []file {
			files[0].body = append(files[0].body, make([]byte, 2<<20)...)
			return files
		})
		wide = rebuild(t, wide, manifestOf(t, func(m map[string]any) {
			db := m["files"].([]any)[0].(map[string]any)
			db["size"] = db["size"].(float64) + 2<<20
		}))
		dir := t.TempDir()
		target := filepath.Join(dir, "x"+Extension)
		put(t, target, []byte("kept"))
		backups := filepath.Join(t.TempDir(), "backups")
		full(4 << 10)
		if _, err := Extract(t.Context(), wide, t.TempDir()); !outfile.Full(err) {
			t.Fatal("unpacking:", err)
		}
		if _, err := Write(t.Context(), target, src, when); !outfile.Full(err) {
			t.Fatal("writing:", err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 || string(get(t, target)) != "kept" {
			t.Fatal(left)
		}
		if _, err := Safety(t.Context(), src, backups, when); err == nil {
			t.Fatal("a safety backup appeared")
		}
		if left, _ := os.ReadDir(backups); len(left) != 0 {
			t.Fatal("left", left)
		}
	})
}

// A database another program holds is not a damaged one: only a damaged one
// may be set aside.
func TestHeldDatabaseIsNotUnreadable(t *testing.T) {
	f := profile(t, 20)
	other, err := sql.Open("sqlite", f.Database)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	if _, err := other.Exec("BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	if bad, err := Unreadable(t.Context(), f.Database); bad || err == nil {
		t.Fatal(bad, err)
	}
}
