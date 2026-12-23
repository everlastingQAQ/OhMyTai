package sqlitestore

import "testing"

func TestLocalPathSeparators(t *testing.T) {
	// String checks only. Never pass any of these paths to a filesystem API.
	for _, path := range []string{`\\host\share`, "//host/share", `\/host`, `/\host`} {
		if localPath(path) {
			t.Fatal("double path separator accepted")
		}
	}
	for _, path := range []string{`C:\local\test.sqlite`, "C:/local/test.sqlite", "test.sqlite"} {
		if !localPath(path) {
			t.Fatal("local database path rejected")
		}
	}
}
