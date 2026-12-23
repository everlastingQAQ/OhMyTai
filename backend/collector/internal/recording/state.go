package recording

import (
	"slices"
	"time"

	"ohmytai/backend/activity"
)

func (p *Pending) update() {
	s := &p.state
	s.NearCapacity = s.PendingSeconds*5 >= p.seconds*4 || s.PendingBytes*5 >= p.bytes*4
	p.refresh(s.State == "stalled" && s.PendingSeconds > 0)
	signal(p.changes)
}

func (p *Pending) refresh(stalled bool) {
	s := &p.state
	state := "ok"
	switch {
	case p.phase == "failed" || p.phase == "verifying":
		state = p.phase
	case s.Full:
		state = "full"
	case stalled:
		state = "stalled"
	case p.phase == "retrying":
		state = "retrying"
	case s.PendingSeconds > 0 && time.Since(s.LastCommit) >= 30*time.Second:
		state = "delayed"
	}
	if s.State != state {
		s.State, s.Since = state, time.Now()
		signal(p.changes)
	}
}

// Snapshot samples the gate independently of the blocked operation. Waiting
// outside the gate (including behind a stalled read) is not a stalled write.
func (p *Pending) Snapshot(a activity.Activity) WriteState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.finished {
		p.refresh(p.state.PendingSeconds > 0 && a.Op != "" && a.Op != "read" && time.Since(a.Since) >= 2*time.Second)
	}
	return p.state
}

func (p *Pending) LastClass() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastClass
}
func (p *Pending) Losses() []Loss {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.losses)
}

// Losses can arrive out of order: an overflow can precede abandonment of
// an older batch. Keep intervals sorted and merge the closest gaps first.
func (p *Pending) lose(second int64) {
	p.state.LostConfirmed++
	start := time.Unix(second, 0).UTC()
	i, _ := slices.BinarySearchFunc(p.losses, start, func(v Loss, t time.Time) int { return v.Start.Compare(t) })
	p.losses = slices.Insert(p.losses, i, Loss{Start: start, End: start.Add(time.Second), Seconds: 1})
	for len(p.losses) > 1 {
		closest := 0
		gap := func(i int) time.Duration { return p.losses[i+1].Start.Sub(p.losses[i].End) }
		for j := 1; j+1 < len(p.losses); j++ {
			if gap(j) < gap(closest) {
				closest = j
			}
		}
		dist := gap(closest)
		if len(p.losses) <= 16 && dist > 0 {
			return
		}
		a, b := &p.losses[closest], p.losses[closest+1]
		a.Mixed = a.Mixed || b.Mixed || dist != 0
		a.Seconds += b.Seconds
		if b.End.After(a.End) {
			a.End = b.End
		}
		p.losses = slices.Delete(p.losses, closest+1, closest+2)
	}
}
