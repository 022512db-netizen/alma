package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestC3PermLaunchFrame(t *testing.T) {
	src := mygo.Rectangle{X: 400, Y: 600, Width: 60, Height: 24}
	dst := mygo.Rectangle{X: 900, Y: 700, Width: gwmPermW, Height: gwmPermH}

	r, op := c3PermLaunchFrame(src, dst, 0)
	if r != src || op != 0.9 {
		t.Fatalf("t=0: %+v %.2f", r, op)
	}
	if r, op := c3PermLaunchFrame(src, dst, c3PermLaunchResponse); r != dst || op != 1 {
		t.Fatalf("t=0.72 hard cut: %+v %.2f", r, op)
	}
	// Critically damped: size and opacity only grow, never overshoot.
	prevW, prevOp := 0, 0.0
	liftSeen := false
	for i := 1; i < 45; i++ {
		el := float64(i) * 0.016
		r, op := c3PermLaunchFrame(src, dst, el)
		if r.Width < prevW || op < prevOp || r.Width > dst.Width || op > 1 {
			t.Fatalf("t=%.3f: %+v %.3f after %d/%.3f", el, r, op, prevW, prevOp)
		}
		prevW, prevOp = r.Width, op
		// The path arcs above both ends (screen y grows down).
		if cy := r.Y + r.Height/2; cy < min(src.Y+src.Height/2, dst.Y+dst.Height/2) {
			liftSeen = true
		}
		omega := 2 * math.Pi / c3PermLaunchResponse
		p := 1 - math.Exp(-omega*el)*(1+omega*el)
		if want := 0.9 + 0.1*p; math.Abs(op-want) > 1e-9 {
			t.Fatalf("opacity %.4f, want %.4f", op, want)
		}
	}
	if !liftSeen {
		t.Fatal("no lift above the endpoints")
	}
	// Nearly done before the cut (the spring is at ~98% by 0.7s).
	if r, _ := c3PermLaunchFrame(src, dst, 0.7); c3Abs(r.X-dst.X) > 12 || c3Abs(r.Width-dst.Width) > 12 {
		t.Fatalf("t=0.7 far from target: %+v", r)
	}
}

func c3Abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestC3PermLaunchSource(t *testing.T) {
	got := c3PermScreenRect(mygo.Rectangle{X: 100, Y: 50, Width: 800, Height: 600}, ui.Rect{X: 10.4, Y: 20.6, W: 30, H: 12})
	if want := (mygo.Rectangle{X: 110, Y: 71, Width: 40, Height: 20}); got != want {
		t.Fatalf("screen rect %+v, want %+v", got, want)
	}
	// Retargeting only while a launch runs; the first target never
	// overrides one the tracker already handed over.
	l := &c3PermLaunch
	l.mu.Lock()
	l.active, l.hasTarget, l.gen = false, false, 7
	l.mu.Unlock()
	if c3PermLaunchRetarget(mygo.Rectangle{X: 1}) {
		t.Fatal("retarget taken with no launch")
	}
	l.mu.Lock()
	l.active = true
	l.mu.Unlock()
	if !c3PermLaunchRetarget(mygo.Rectangle{X: 2}) {
		t.Fatal("running launch ignored the tracker")
	}
	c3PermLaunchSetTarget(7, mygo.Rectangle{X: 3})
	if l.target.X != 2 {
		t.Fatalf("target %d, want the tracker's", l.target.X)
	}
	l.mu.Lock()
	l.active, l.hasTarget = false, false
	l.mu.Unlock()
	// No source: nothing to take.
	if _, ok := c3PermTakeSource(); ok {
		t.Fatal("stale source")
	}
}
