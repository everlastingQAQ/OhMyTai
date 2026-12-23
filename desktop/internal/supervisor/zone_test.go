package supervisor

import (
	"context"
	"testing"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/zone"
)

func TestZoneFailureRecoveryAndDate(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	d := r.deps()
	fp, loc := "utc", time.UTC
	d.Zone = zone.New(func() (string, *time.Location, error) { return fp, loc, nil })
	s := r.run(d)
	st := r.waitPhase(Recording)
	if st.FirstDate != "2026-12-01" || st.Zone != "ok" {
		t.Fatal(st)
	}
	loc = nil
	if !d.Zone.Check() || s.Status().Zone != "fallback" || d.Zone.Check() {
		t.Fatal("fallback not visible or repeated", s.Status())
	}
	if current, rev := d.Zone.Current(); current != time.UTC || rev != 1 {
		t.Fatal("lost usable rule")
	}
	loc = time.UTC
	if !d.Zone.Check() || s.Status().Zone != "ok" {
		t.Fatal("same-fingerprint recovery missed")
	}
	if _, rev := d.Zone.Current(); rev != 1 {
		t.Fatal("unchanged rule advanced", rev)
	}
	fp, loc = "west", time.FixedZone("west", -5*3600)
	if !d.Zone.Check() || s.Status().FirstDate != "2026-11-30" {
		t.Fatal("stale firstDate", s.Status())
	}
	if _, e := s.ReadDay(context.Background(), "2026-12-01", 1); e == nil || e.Code != ipc.CodeZoneStale {
		t.Fatal(e)
	}
	if day, e := s.ReadDay(context.Background(), "2026-12-01", 2); e != nil || day.ZoneRev != 2 {
		t.Fatal(e)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}

func TestDayChangingRulesBeforeReply(t *testing.T) {
	r := newRig(t, "", nil)
	writeSettings(t, r.dir, false)
	d := r.deps()
	loc := time.UTC
	d.Zone = zone.New(func() (string, *time.Location, error) { return loc.String(), loc, nil })
	fetched, release := make(chan struct{}), make(chan struct{})
	d.ReadDay = func(ctx context.Context, st *activity.Store, date string, l *time.Location) (dayview.Day, uint64, error) {
		day, rev, err := dayview.ReadDayVersioned(ctx, st, date, l)
		close(fetched)
		<-release
		return day, rev, err
	}
	s := r.run(d)
	r.waitPhase(Recording)
	reply := make(chan *ipc.Error, 1)
	go func() { _, e := s.ReadDay(context.Background(), "2026-12-01", 1); reply <- e }()
	<-fetched
	loc = time.FixedZone("east", 8*3600)
	d.Zone.Check()
	close(release)
	if e := <-reply; e == nil || e.Code != ipc.CodeZoneStale {
		t.Fatal("old day escaped across rule change", e)
	}
	s.Stop()
	if _, ok := r.waitResult(5 * time.Second); !ok {
		t.Fatal("shutdown timeout")
	}
}
