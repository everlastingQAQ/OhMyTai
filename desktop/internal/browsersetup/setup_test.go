package browsersetup

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ohmytai/desktop/internal/browserwire"
)

type fakeRegistry map[string]string

func (r fakeRegistry) Read(b string) (string, bool, error) { v, ok := r[b]; return v, ok, nil }
func (r fakeRegistry) Write(b, v string) error             { r[b] = v; return nil }
func (r fakeRegistry) Delete(b string) error               { delete(r, b); return nil }

func setup(t *testing.T, reg fakeRegistry) *Setup {
	return &Setup{Dir: filepath.Join(t.TempDir(), "browser"), Browsers: []string{"chrome", "edge"}, Registry: reg,
		Helper: []byte("helper one"), Suffix: ".exe", Where: browserwire.Where{App: `C:\OhMyTai.exe`}}
}

func TestInstall(t *testing.T) {
	s := setup(t, fakeRegistry{})
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var host struct {
		Name    string   `json:"name"`
		Path    string   `json:"path"`
		Type    string   `json:"type"`
		Origins []string `json:"allowed_origins"`
	}
	if err := json.Unmarshal(read(s.manifest()), &host); err != nil {
		t.Fatal(err)
	}
	if host.Name != browserwire.HostName || host.Type != "stdio" || !slices.Equal(host.Origins, []string{browserwire.Origin}) ||
		string(read(host.Path)) != "helper one" || filepath.Dir(host.Path) != s.Dir {
		t.Fatal(host)
	}
	same := func(a, b string) bool { return strings.EqualFold(a, b) }
	if !s.IsHelper(host.Path, same) || s.IsHelper(filepath.Join(t.TempDir(), filepath.Base(host.Path)), same) || s.IsHelper(filepath.Join(s.Dir, "other.exe"), same) {
		t.Fatal("which programs are ours")
	}
	// A new build: a new helper beside the old, which goes once it may.
	s.Helper = []byte("helper two")
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(read(s.manifest()), &host); err != nil || string(read(host.Path)) != "helper two" {
		t.Fatal(host, err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, helperStem+"*")); len(left) != 1 {
		t.Fatal(left)
	}
	if err := (&Setup{Dir: s.Dir}).Install(); err == nil {
		t.Fatal("a build without a helper set itself up")
	}
}

// The folder is shown and copied as it is, so it has to be the one the files
// are in whatever the data directory is called.
func TestTheFolderUnderAnyName(t *testing.T) {
	s := setup(t, fakeRegistry{})
	s.Dir = filepath.Join(t.TempDir(), "张 伟 (工作) & co", "数据", "browser")
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	if s.Folder() != filepath.Join(s.Dir, "extension") {
		t.Fatal(s.Folder())
	}
	if _, err := os.Stat(filepath.Join(s.Folder(), "manifest.json")); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyOurOwnRegistration(t *testing.T) {
	reg := fakeRegistry{"chrome": `C:\someone\else.json`}
	s := setup(t, reg)
	taken, err := s.Register()
	if err != nil || !slices.Equal(taken, []string{"chrome"}) || reg["chrome"] != `C:\someone\else.json` || reg["edge"] != s.manifest() {
		t.Fatal(taken, err, reg)
	}
	if err := s.Unregister(); err != nil || len(reg) != 1 || reg["chrome"] != `C:\someone\else.json` {
		t.Fatal(err, reg)
	}
}

// The extension's files and its version move together: a browser takes new
// files in only when the version says there are some.
func TestANewExtensionHasANewVersion(t *testing.T) {
	h := sha256.New()
	names, err := fs.Glob(extension, "extension/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := extension.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		h.Write([]byte(name))
		h.Write(b)
	}
	got := Version() + " " + hex.EncodeToString(h.Sum(nil))[:16]
	if got != released {
		t.Fatalf("the extension is now %q. If its files changed since a release that had it, raise the version in manifest.json; then write the line here.", got)
	}
}

// The registration and the helper let in one extension: the one whose ID
// follows from the key in the manifest.
func TestTheIDFollowsFromTheKey(t *testing.T) {
	b, err := extension.ReadFile("extension/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Key         string   `json:"key"`
		Incognito   string   `json:"incognito"`
		Permissions []string `json:"permissions"`
		Hosts       []string `json:"host_permissions"`
		Scripts     []any    `json:"content_scripts"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	der, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	id := []byte(hex.EncodeToString(sum[:16]))
	for i, c := range id {
		if c <= '9' {
			id[i] = 'a' + c - '0'
		} else {
			id[i] = 'k' + c - 'a'
		}
	}
	if string(id) != browserwire.ExtensionID {
		t.Fatal(string(id))
	}
	if m.Incognito != "not_allowed" || !slices.Equal(m.Permissions, []string{"nativeMessaging", "tabs", "favicon"}) || m.Hosts != nil || m.Scripts != nil {
		t.Fatal("the extension asks for more than it did", m)
	}
}
