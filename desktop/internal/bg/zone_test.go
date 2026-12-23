package bg

import (
	"testing"
	"time"

	"ohmytai/desktop/internal/zone"
)

func TestScheduledZoneRenewal(t *testing.T) {
	z := zone.Fixed(time.UTC)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	old := z.TableAt(now)
	stop, done := make(chan struct{}), make(chan struct{})
	tables := make(chan zone.Table, 1)
	go func() {
		defer close(done)
		renewZone(stop, 10*time.Millisecond, func() {
			select {
			case tables <- z.TableAt(now.Add(24 * time.Hour)):
			default:
			}
		})
	}()
	select {
	case next := <-tables:
		if next.ZoneRev != old.ZoneRev || next.ValidUntil <= old.ValidUntil || next.ValidUntil <= now.Add(37*time.Hour).Unix() {
			t.Fatal(old, next)
		}
	case <-time.After(time.Second):
		t.Fatal("no renewal")
	}
	close(stop)
	<-done
}
