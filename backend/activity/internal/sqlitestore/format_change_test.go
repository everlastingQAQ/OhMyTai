package sqlitestore

import "testing"

// A tripwire for whoever changes the database format.
func TestChangingTheFormatNeedsASafetyBackup(t *testing.T) {
	if schemaVersion != 1 {
		t.Fatal("before converting a database, desktop/internal/backup.Safety must copy it: " +
			"let SnapshotFile and Inspect read the old version, raise backup.Schema, call Safety, then raise this number")
	}
}
