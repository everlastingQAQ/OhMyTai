package ui

import (
	"testing"
	"time"

	"ohmytai/desktop/internal/backup"
	"ohmytai/desktop/internal/lang"
)

func TestSuggestedNames(t *testing.T) {
	if backupExtension != backup.Extension {
		t.Error("the dialogs and the format name backups differently")
	}
	if got := backupName(time.Date(2026, 12, 24, 23, 0, 0, 0, time.UTC), lang.ZH); got != "OhMyTai-备份-2026-12-24.otbak" {
		t.Error(got)
	}
	for _, c := range []struct{ kind, from, to, want string }{
		{"intervals", "2026-12-01", "2026-12-24", "OhMyTai-明细-2026-12-01至2026-12-24.csv"},
		{"daily", "2026-12-24", "2026-12-24", "OhMyTai-每日合计-2026-12-24.csv"},
		{"daily", `..\..\x`, "a/b", "OhMyTai-每日合计.csv"},
	} {
		if got := exportName(c.kind, c.from, c.to, lang.ZH); got != c.want {
			t.Errorf("%s %s %s: %s", c.kind, c.from, c.to, got)
		}
	}
}

func TestSuggestedNamesInEnglish(t *testing.T) {
	if got := backupName(time.Date(2026, 12, 24, 23, 0, 0, 0, time.UTC), lang.EN); got != "OhMyTai-backup-2026-12-24.otbak" {
		t.Error(got)
	}
	for _, c := range []struct{ kind, from, to, want string }{
		{"intervals", "2026-12-01", "2026-12-24", "OhMyTai-sessions-2026-12-01-to-2026-12-24.csv"},
		{"daily", "2026-12-24", "2026-12-24", "OhMyTai-daily-totals-2026-12-24.csv"},
	} {
		if got := exportName(c.kind, c.from, c.to, lang.EN); got != c.want {
			t.Errorf("%s %s %s: %s", c.kind, c.from, c.to, got)
		}
	}
}
