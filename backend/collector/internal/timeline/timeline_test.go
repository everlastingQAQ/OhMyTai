package timeline

import (
	"testing"
	"time"

	"ohmytai/backend/collector/observe"
)

func point(i int) Point {
	return Point{Sample: observe.Sample{At: time.Unix(100+int64(i), 0), Tick: uint64(i * 1000), Input: uint32(i * 1000), App: "A"}}
}
func TestDiscontinuities(t *testing.T) {
	for _, mutate := range []func(*Point){
		func(p *Point) { p.Lost = true },
		func(p *Point) { p.At = p.At.Add(-3 * time.Second) },
		func(p *Point) { p.At = p.At.Add(time.Hour) },
		func(p *Point) { p.Tick += 5000 },
	} {
		var c Clock
		c.Push(point(1))
		c.Push(point(2))
		p := point(3)
		mutate(&p)
		if len(c.Push(p)) != 0 || c.ready {
			t.Fatal("inferred usage over a discontinuity")
		}
	}
}
func TestLateAndWrap(t *testing.T) {
	var c Clock
	c.Push(point(1))
	c.Push(point(2))
	if len(c.Push(point(1))) != 0 {
		t.Fatal("late")
	}
	if v := c.Push(point(3)); len(v) != 1 || v[0].Start != 102 || len(v[0].Candidates) != 1 || v[0].Candidates[0].State != Active {
		t.Fatal(v)
	}
	for _, base := range []uint64{1<<32 - 500, 3000} {
		c = Clock{}
		a, b := point(1), point(2)
		a.Tick = base
		a.Input = uint32(base)
		b.Tick = base + 1000
		b.Input = 500
		c.Push(a)
		c.Push(b)
		if c.ready {
			t.Fatal("wrap or rollback resurrected input")
		}
	}
}
