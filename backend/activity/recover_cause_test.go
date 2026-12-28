package activity_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ohmytai/backend/activity"
)

// A database the system will not let be read is not a damaged one: what is
// taken for damaged may be set aside.
func TestRecoverOfAHeldDatabaseIsNotDamage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "held.db")
	if err := recorded(t, path, 20).Close(); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	if _, err := other.Exec("BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	if _, err := activity.Recover(t.Context(), path); !errors.Is(err, activity.ErrStorage) {
		t.Fatal(err)
	}
}

func TestLoneJournalIsNotAnInterruptedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.db")
	if err := os.WriteFile(path+"-journal", []byte("left behind"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := activity.Interrupted(path); ok || err != nil {
		t.Fatal(ok, err)
	}
}

// A later format may use another journal mode; it is still newer, not damaged.
func TestNewerInAnotherJournalMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "later.db")
	if err := recorded(t, path, 20).Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b[18], b[19], b[63] = 2, 2, 2
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := activity.Inspect(t.Context(), path); !activity.Newer(path) || !errors.Is(err, activity.ErrNewer) {
		t.Fatal(err)
	}
}
