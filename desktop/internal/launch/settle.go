package launch

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"time"

	"ohmytai/desktop/internal/winutil"
)

type settleDeps struct {
	Self         string
	Home         string
	SamePath     func(a, b string) bool
	SameFile     func(a, b os.FileInfo) bool
	Lock         func() (release func(), owned bool, err error)
	Version      func(path string) (uint64, bool)
	AskDowngrade func() bool
	Running      func() bool
	BgOtherPath  func(home string) bool
	EndRunning   func(allowSameHome bool) bool
	WarnNotEnded func()
	Replace      func(newPath, homePath string) error
	ReadRun      func() (value string, isSZ, exists bool, err error)
	WriteRun     func(home string) error
	Shortcut     func(home string) error
	Start        func(home, arg string) (pid uint32, err error)
	AllowFG      func(pid uint32)
	Clean        func(home string)
}

func isHome(d settleDeps) bool {
	if d.SamePath(d.Self, d.Home) {
		return true
	}
	si, serr := os.Stat(d.Self)
	hi, herr := os.Stat(d.Home)
	return serr == nil && herr == nil && d.SameFile(si, hi)
}

// settle moves a double-clicked build into Home and takes over from any
// running copy. done=true means the caller exits immediately with code;
// done=false means fall through and run from the current executable.
func settle(d settleDeps) (done bool, code int) {
	if d.Self == "" || d.Home == "" {
		return false, 0
	}
	// Step 1: already home, only make room for itself.
	if isHome(d) {
		if !othersGone(d) {
			return true, ExitActivateErr
		}
		d.Clean(d.Home)
		return false, 0
	}
	// Step 2: serialize concurrent double clicks.
	rel, owned, err := d.Lock()
	if err != nil {
		return false, 0
	}
	if !owned {
		return true, ExitOK
	}
	defer rel()

	_, statErr := os.Stat(d.Home)
	homeExists := statErr == nil
	if statErr != nil && !os.IsNotExist(statErr) {
		return false, 0
	}
	arg := "--settled=first"
	if homeExists {
		// Step 3: identical bytes already installed.
		if sameBytes(d.Self, d.Home) {
			return openHome(d)
		}
		arg = "--settled=update"
		// Step 4: home is newer than this build (missing/unreadable version counts as older).
		selfVer, selfOK := d.Version(d.Self)
		homeVer, homeOK := d.Version(d.Home)
		if homeOK && (!selfOK || homeVer > selfVer) {
			if !d.AskDowngrade() {
				return openHome(d)
			}
			arg = "--settled" // nothing new to tell about
		}
	}
	// Step 5: stage next to home, flush, read back and verify before touching anything running.
	newPath := d.Home + ".new"
	if err := os.MkdirAll(filepath.Dir(d.Home), 0o700); err != nil {
		return false, 0
	}
	if err := copyVerified(d.Self, newPath); err != nil {
		_ = os.Remove(newPath)
		return false, 0
	}
	// Step 6: cleanly stop any running background and window.
	if d.Running() && !d.EndRunning(true) {
		_ = os.Remove(newPath)
		d.WarnNotEnded()
		return true, ExitActivateErr
	}
	// Step 7: swap new file into place.
	if err := d.Replace(newPath, d.Home); err != nil {
		_ = os.Remove(newPath)
		return false, 0
	}
	return finishSettle(d, arg, !homeExists)
}

// othersGone ends a background that runs from another folder while home stays
// as it is. Home could not start beside it.
func othersGone(d settleDeps) bool {
	if !d.BgOtherPath(d.Home) || d.EndRunning(false) {
		return true
	}
	d.WarnNotEnded()
	return false
}

// openHome opens what is installed already.
func openHome(d settleDeps) (bool, int) {
	if !othersGone(d) {
		return true, ExitActivateErr
	}
	return finishSettle(d, "--settled", false)
}

func finishSettle(d settleDeps, arg string, firstInstall bool) (bool, int) {
	// Step 8: rewrite HKCU\...\Run\OhMyTai only when it already has our exact form.
	if value, isSZ, exists, err := d.ReadRun(); err == nil && exists && isSZ {
		if exe, ok := winutil.ParseAutostart(value); ok && !d.SamePath(exe, d.Home) {
			_ = d.WriteRun(d.Home)
		}
	}
	// Step 9: create Start menu shortcut on first install only; failure is non-fatal.
	if firstInstall && d.Shortcut(d.Home) != nil {
		arg = "--settled" // the page must not send anyone to the Start menu
	}
	// Step 10: launch home in its own directory so the unpacked folder can be deleted.
	pid, err := d.Start(d.Home, arg)
	if err != nil {
		return false, 0
	}
	d.AllowFG(pid)
	return true, ExitOK
}

func copyVerified(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if !sameBytes(src, dst) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func sameBytes(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	sa, err := fa.Stat()
	if err != nil {
		return false
	}
	sb, err := fb.Stat()
	if err != nil || sa.Size() != sb.Size() {
		return false
	}
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		if ea == io.EOF || ea == io.ErrUnexpectedEOF {
			return eb == io.EOF || eb == io.ErrUnexpectedEOF
		}
		if ea != nil || eb != nil {
			return false
		}
	}
}

// replaceWithRetry retries replacing home with newPath for up to 3 s (AV scanners
// can briefly hold a freshly written exe). If home itself is in use, it renames
// home to .old first and restores .old if placing newPath fails.
func replaceWithRetry(newPath, homePath string, move func(src, dst string, writeThrough bool) error, sleep func(time.Duration), now func() time.Time) error {
	deadline := now().Add(3 * time.Second)
	var err error
	for {
		err = move(newPath, homePath, true)
		if err == nil {
			return nil
		}
		if !now().Before(deadline) {
			break
		}
		sleep(150 * time.Millisecond)
	}
	oldPath := homePath + ".old"
	_ = os.Remove(oldPath)
	if rerr := move(homePath, oldPath, false); rerr != nil {
		return err
	}
	if rerr := move(newPath, homePath, true); rerr != nil {
		_ = move(oldPath, homePath, false)
		return rerr
	}
	return nil
}

func cleanHomeFiles(home string) {
	if home == "" {
		return
	}
	_ = os.Remove(home + ".old")
	_ = os.Remove(home + ".new")
}
