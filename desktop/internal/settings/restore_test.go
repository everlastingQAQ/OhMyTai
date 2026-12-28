package settings

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func catalogued(exe, name, category, policy, source string) App {
	return App{ID: "v0000000000000000000000000000000" + name[len(name)-1:], Exe: exe, Name: name, Category: category, Policy: policy, Source: source}
}

func granted(mode string, apps ...App) Settings {
	s := Default()
	s.Mode, s.Apps, s.Rev = mode, apps, 3
	s.Consent = Consent{Granted: true, At: "2026-01-02T03:04:05Z", TextVersion: ConsentTextVersion}
	s.Paused = false
	return s
}

func byName(s Settings, name string) App {
	for _, a := range s.Apps {
		if a.Name == name {
			return a
		}
	}
	return App{}
}

func TestRestoreNeverWidens(t *testing.T) {
	editor := App{Exe: "editor.exe", Name: "Editor", Category: "Work", Policy: "Standard", Source: "user"}
	chat := App{Exe: "chat.exe", Name: "Chat", Category: "Communication", Policy: "Standard", Source: "user"}
	hidden := editor
	hidden.Policy = "Exclude"

	// Consent, pause and autostart are the current ones, whatever the backup
	// held.
	from := granted(Automatic, editor, chat)
	from.Autostart = true
	current := Default()
	current.Rev = 7
	got, err := Restore(current, from)
	if err != nil || got.Consent.Granted || !got.Paused || got.Autostart || got.Rev != 7 || len(got.Apps) != 2 {
		t.Fatal(got, err)
	}

	// An app excluded now stays so, also when the backup does not have it.
	for _, from := range []Settings{granted(Automatic, editor, chat), granted(Automatic, chat)} {
		got, err := Restore(granted(Automatic, hidden), from)
		if err != nil || byName(got, "Editor").Policy != "Exclude" || byName(got, "Chat").Policy != "Standard" {
			t.Fatal(got.Apps, err)
		}
	}

	// Recording only chosen apps stays that way.
	got, err = Restore(granted(Selected, chat), granted(Automatic, editor, chat, catalogued("tool.exe", "Tool1", "Other", "Standard", "user")))
	if err != nil || got.Mode != Selected {
		t.Fatal(got, err)
	}
	for _, a := range got.Apps {
		if got.Allowed(a) != (a.Name == "Chat") {
			t.Fatal(a)
		}
	}

	// And the other way round it may narrow.
	got, err = Restore(granted(Automatic, chat), granted(Selected, editor))
	if err != nil || got.Mode != Selected {
		t.Fatal(got, err)
	}
}

func TestRestoreSameStateIsTheSame(t *testing.T) {
	s := granted(Automatic,
		App{Exe: "editor.exe", Name: "Editor", Category: "k00000001", Policy: "Standard", Source: "user"},
		catalogued("tool.exe", "Tool2", Uncategorized, "Exclude", "catalog"))
	s.Categories = append(s.categories()[:2:2], Category{"k00000001", "写代码", "teal"}, Category{other, "其他", "grey"})
	for _, mode := range []string{Automatic, Selected} {
		s.Mode = mode
		if err := s.Validate(); err != nil {
			t.Fatal(err)
		}
		got, err := Restore(s, s)
		if err != nil || !reflect.DeepEqual(got, s) {
			t.Fatal(mode, got, s, err)
		}
	}
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	st := &Store{Path: filepath.Join(dir, "settings.json")}
	s := granted(Selected, App{Exe: "editor.exe", Name: "Editor", Category: "k00000001", Policy: "Standard", Source: "user"})
	s.Categories = []Category{{"k00000001", "写代码", "teal"}, {other, "其他", "grey"}}
	saved, err := st.Save(s)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	main, extra := read("settings.json"), read("categories.json")
	got, err := Check(main, extra)
	if err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatal(got, saved, err)
	}
	for _, bad := range [][2][]byte{{nil, extra}, {[]byte("{}"), extra}, {main, []byte("{}")}, {append(bytes.Clone(main), 'x'), extra},
		{bytes.Replace(main, []byte(`"mode"`), []byte(`"more": 1, "mode"`), 1), extra}} {
		if _, err := Check(bad[0], bad[1]); err == nil {
			t.Fatalf("accepted %q %q", bad[0], bad[1])
		}
	}
}
