package supervisor

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReadPreservesErrors(t *testing.T) {
	g := newGate(time.Second, time.Second, nil)
	defer g.close()
	errRead := errors.New("read")
	for range 100 {
		_, err := g.read(context.Background(), func(context.Context) (any, error) { return nil, errRead })
		if !errors.Is(err, errRead) {
			t.Fatal("masked read error", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := g.read(ctx, func(context.Context) (any, error) { t.Error("invoked after cancellation"); return nil, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	g.close()
	g.wait()
}

func TestStallTimerJoinsReader(t *testing.T) {
	reports := make(chan bool, 4)
	hold := make(chan struct{})
	g := newGate(40*time.Millisecond, 10*time.Millisecond, func(on bool) {
		reports <- on
		if on {
			<-hold
		}
	})
	result := make(chan error, 1)
	go func() {
		_, err := g.read(context.Background(), func(context.Context) (any, error) { <-reports; return nil, nil })
		result <- err
	}()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	_, err := g.read(context.Background(), func(context.Context) (any, error) { t.Error("old callback not joined"); return nil, nil })
	if !errors.Is(err, errGateBusy) {
		t.Fatal(err)
	}
	close(hold)
	g.close()
	g.wait()
	if on := <-reports; on {
		t.Fatal("stale stalled indicator")
	}
}
