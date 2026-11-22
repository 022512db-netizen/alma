//go:build windows

package app

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

// TestSlwLive grabs the primary display and moves the pointer, in a signed-in
// session (a scheduled task with /IT: ssh's session has no desktop). Set
// ALMA_SLW_LIVE to a folder for the shots.
func TestSlwLive(t *testing.T) {
	dir := os.Getenv("ALMA_SLW_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	if err := slwCheckDesktop(); err != nil {
		t.Fatalf("desktop: %v", err)
	}
	for _, c := range []struct {
		name   string
		maxW   int
		cursor bool
	}{{"full", 0, true}, {"1280", 1280, true}, {"nocursor", 1280, false}} {
		jpg, w, h, err := slwShot(slwShotRequest{MaxWidth: c.maxW, Quality: 0.55, Cursor: c.cursor})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		t.Logf("%s: %d×%d, %d bytes", c.name, w, h, len(jpg))
		if err := os.WriteFile(filepath.Join(dir, c.name+".jpg"), jpg, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mon, err := slwMonitor(nil)
	if err != nil {
		t.Fatal(err)
	}
	getPos := slwUser32.NewProc("GetCursorPos")
	var was [2]int32
	getPos.Call(uintptr(unsafe.Pointer(&was)))
	defer func() {
		slwUser32.NewProc("SetCursorPos").Call(uintptr(was[0]), uintptr(was[1]))
	}()
	for _, f := range [][2]float64{{0.25, 0.5}, {0.5, 0.5}, {0.9, 0.1}} {
		if err := slwInput(slwInputArgs{Kind: "pointer", Action: "move", X: f[0], Y: f[1]}); err != nil {
			t.Fatalf("move: %v", err)
		}
		var at [2]int32
		getPos.Call(uintptr(unsafe.Pointer(&at)))
		wx := slwFrac(mon.Left, mon.Right-mon.Left, f[0])
		wy := slwFrac(mon.Top, mon.Bottom-mon.Top, f[1])
		if d := max(abs32(at[0]-wx), abs32(at[1]-wy)); d > 1 {
			t.Errorf("move %v: cursor at %v, want (%d, %d)", f, at, wx, wy)
		}
	}
	// A key nothing reacts to: SendInput takes it.
	if err := slwSendKeys([]slwKeyInput{{VK: slwVKShift}, {VK: slwVKShift, Flags: slwKeyUp}}); err != nil {
		t.Fatalf("keys: %v", err)
	}
	t.Logf("monitor %+v", mon)
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
