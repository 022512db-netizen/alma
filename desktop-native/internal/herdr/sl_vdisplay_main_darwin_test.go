//go:build darwin

package herdr

import (
	"os"
	"sync"
	"testing"
	"time"
)

// This app's own windows are moved on the main thread, never from the
// caller's (a timer goroutine killed Alma 0.4.1325 with "Must only be used
// from the main thread"); another app's are moved where the call is.
func TestSlVDMoveWindowsOfOwnWindowsGoThroughMain(t *testing.T) {
	var mu sync.Mutex
	var moved []int32
	var onMainRuns int
	prevMove, prevMain := slVDMoveWindowsFn, SlVDOnMain
	t.Cleanup(func() { slVDMoveWindowsFn, SlVDOnMain = prevMove, prevMain })
	slVDMoveWindowsFn = func(pid int32, _ map[uint32]slCGRect) {
		mu.Lock()
		defer mu.Unlock()
		moved = append(moved, pid)
	}
	SlVDOnMain = func(f func()) {
		mu.Lock()
		onMainRuns++
		mu.Unlock()
		go f()
	}
	own := int32(os.Getpid())
	frames := map[uint32]slCGRect{1: {0, 0, 100, 100}}

	slVDMoveWindowsOf(own+1, frames)
	if onMainRuns != 0 || len(moved) != 1 || moved[0] != own+1 {
		t.Fatalf("another app's windows: onMain %d, moved %v", onMainRuns, moved)
	}
	slVDMoveWindowsOf(own, frames)
	if onMainRuns != 1 || len(moved) != 2 || moved[1] != own {
		t.Fatalf("own windows: onMain %d, moved %v (the move must be waited for)", onMainRuns, moved)
	}

	// No main loop (the helper process): its own windows are left alone.
	SlVDOnMain = nil
	slVDMoveWindowsOf(own, frames)
	if len(moved) != 2 {
		t.Fatalf("own windows moved with no main loop: %v", moved)
	}

	// A main thread that never answers holds the display's queue no longer
	// than slVDMainWait.
	SlVDOnMain = func(func()) {}
	start := time.Now()
	slVDMoveWindowsOf(own, frames)
	if d := time.Since(start); d < slVDMainWait-100*time.Millisecond || d > slVDMainWait+time.Second {
		t.Fatalf("blocked main thread waited %v, want about %v", d, slVDMainWait)
	}
}

func TestSlVDRaiseWindowOfOwnWindowsGoThroughMain(t *testing.T) {
	var mu sync.Mutex
	var raised [][2]uint32
	var onMainRuns int
	prevRaise, prevMain := slVDRaiseWindowFn, SlVDOnMain
	t.Cleanup(func() { slVDRaiseWindowFn, SlVDOnMain = prevRaise, prevMain })
	slVDRaiseWindowFn = func(pid int32, wid uint32) {
		mu.Lock()
		defer mu.Unlock()
		raised = append(raised, [2]uint32{uint32(pid), wid})
	}
	SlVDOnMain = func(f func()) {
		mu.Lock()
		onMainRuns++
		mu.Unlock()
		go f()
	}
	own := int32(os.Getpid())

	slVDRaiseWindowOf(own+1, 10)
	if onMainRuns != 0 || len(raised) != 1 || raised[0] != [2]uint32{uint32(own + 1), 10} {
		t.Fatalf("another app: onMain %d, raised %v", onMainRuns, raised)
	}
	slVDRaiseWindowOf(own, 20)
	if onMainRuns != 1 || len(raised) != 2 || raised[1] != [2]uint32{uint32(own), 20} {
		t.Fatalf("own app: onMain %d, raised %v", onMainRuns, raised)
	}
}
