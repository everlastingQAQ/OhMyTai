package sqlitestore

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"ohmytai/backend/activity/internal/record"
	"ohmytai/backend/activity/internal/span"
)

func TestNoTransientIdentityInFinalStops(t *testing.T) {
	db := openDB(t, ":memory:")
	write(t, db, active(0, 600))
	// The old row spans two separate windows. Reinserting its whole tail
	// after the first cut would cross the second stop. Also check new input.
	_, err := db.db.Exec(`CREATE TEMP TRIGGER no_identity BEFORE INSERT ON spans
 WHEN (NEW.app!='' OR NEW.domain!='' OR NEW.category!='') AND
  ((NEW.start_s<120 AND NEW.end_s>60) OR (NEW.start_s<300 AND NEW.end_s>240)
    OR (NEW.start_s<800 AND NEW.end_s>700))
 BEGIN SELECT RAISE(ABORT,'transient identity'); END`)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := stopped(60, 120, span.Paused), stopped(240, 300, span.Locked), stopped(700, 800, span.Excluded)
	write(t, db, active(650, 900), a, b, c)
	assertRows(t, db, active(0, 60), a, active(120, 240), b, active(300, 600), active(650, 700), c, active(800, 900))
	_, err = db.db.Exec(`CREATE TEMP TRIGGER no_insert BEFORE INSERT ON spans BEGIN SELECT RAISE(ABORT,'replay inserted'); END;
 CREATE TEMP TRIGGER no_delete BEFORE DELETE ON spans BEGIN SELECT RAISE(ABORT,'replay deleted'); END`)
	if err != nil {
		t.Fatal(err)
	}
	write(t, db, b, c, active(0, 600), active(650, 900), a)
}

func TestConflictsOutsideEditWindow(t *testing.T) {
	for _, tc := range []struct {
		name, rows string
		edit       span.Span
	}{
		{"hidden pause", "(-500,100,4,'','','',5),(-490,-450,0,'','','',0),(-410,-390,0,'','','',0)", active(0, 60)},
		{"full day pause", "(-86399,1,4,'','','',5),(-490,-450,0,'','','',0),(-410,-390,0,'','','',0),(-200,-20,0,'','','',0),(-5,0,0,'','','',0)", active(0, 60)},
		// A short row just beyond 23h hides a 24h pause crossing the edit by one second.
		{"lifetime", "(-86399,1,4,'','','',5),(-83100,-83000,0,'','','',0),(-400,-300,4,'','','',2),(-5,0,3,'A','','work',0)", active(0, 20)},
		// Here the full 24h lookback must start at the intersecting row's left edge (-10000).
		{"full-left-rewind", "(-96399,-9999,4,'','','',5),(-93000,-92999,3,'A','','work',0),(-10001,-10000,3,'A','','work',0),(-10000,600,3,'A','','work',0)", stopped(0, 20, span.Locked)},
		{"pause inside head", "(0,600,3,'A','','work',0),(60,120,4,'','','',5)", stopped(240, 300, span.Locked)},
		{"pause inside tail", "(0,600,3,'A','','work',0),(500,550,4,'','','',5)", stopped(240, 300, span.Locked)},
		{"pause before head", "(-50,50,4,'','','',5),(0,600,3,'A','','work',0)", stopped(240, 300, span.Locked)},
		{"pause beyond tail", "(0,600,3,'A','','work',0),(500,700,4,'','','',5)", stopped(240, 300, span.Locked)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := syntheticDB(t, testV1DDL, "PRAGMA application_id=0x4f4d5441", "PRAGMA user_version=1", "INSERT INTO spans VALUES "+tc.rows)
			digest := sha256.Sum256(contents(t, path))
			db := openDB(t, path)
			// A statement-level abort would become ErrStorage. Require the
			// earlier validation failure even before the first DELETE or INSERT.
			_, err := db.db.Exec(`CREATE TEMP TRIGGER no_identity BEFORE INSERT ON spans
   WHEN NEW.app!='' OR NEW.domain!='' OR NEW.category!=''
   BEGIN SELECT RAISE(ABORT,'identity inserted'); END;
   CREATE TEMP TRIGGER no_delete BEFORE DELETE ON spans
   BEGIN SELECT RAISE(ABORT,'row removed'); END`)
			if err != nil {
				t.Fatal(err)
			}
			if rows, err := db.Intersect(t.Context(), tc.edit.Range()); err != record.ErrInvalidHistory || rows != nil {
				t.Errorf("read returned %d rows, error %v", len(rows), err)
			}
			if err := record.Write(t.Context(), db, []span.Span{tc.edit}); err != record.ErrInvalidHistory {
				t.Errorf("edit: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if sha256.Sum256(contents(t, path)) != digest {
				t.Fatal("database changed")
			}
			if files, err := os.ReadDir(filepath.Dir(path)); err != nil || len(files) != 1 {
				t.Fatal("unexpected sidecar", err)
			}
		})
	}
}
