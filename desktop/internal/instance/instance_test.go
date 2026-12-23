package instance

import (
	"errors"
	"path/filepath"
	"testing"

	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/winutil"
)

func TestLockExclusive(t *testing.T) {
	sid, err := winutil.UserSID()
	if err != nil {
		t.Fatal(err)
	}
	l := paths.In(filepath.Join(t.TempDir(), "private"))
	release, err := paths.HoldData(l, sid)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	p := l.Lock
	rel, err := Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(p); !errors.Is(err, ErrLocked) {
		t.Fatal("second lock", err)
	}
	if err := rel(); err != nil {
		t.Fatal(err)
	}
	rel2, err := Lock(p)
	if err != nil {
		t.Fatal("not handed over", err)
	}
	rel2()
}

func TestMutexElection(t *testing.T) {
	m, owned, err := Create(BgName("S-1"))
	if err != nil || !owned || !Exists(BgName("S-1")) {
		t.Fatal(owned, err)
	}
	if _, owned2, _ := Create(BgName("S-1")); owned2 {
		t.Fatal("two owners")
	}
	m.Release()
	if Exists(BgName("S-1")) {
		t.Fatal("name survived release")
	}
}
