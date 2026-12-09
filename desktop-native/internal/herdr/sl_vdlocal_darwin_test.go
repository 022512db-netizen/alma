//go:build darwin

package herdr

import (
	"os"
	"testing"
)

// A window the person at the Mac brings forward off the phone's display
// goes back where it was before the display came, and is raised
// (Discord: xiaoyumuxi).
func TestSlVDReclaimPutsItBackWhereItWas(t *testing.T) {
	prevMove, prevRaise := slVDMoveWindowsFn, slVDRaiseWindowFn
	t.Cleanup(func() { slVDMoveWindowsFn, slVDRaiseWindowFn = prevMove, prevRaise })
	var moved map[uint32]slCGRect
	var raised uint32
	slVDMoveWindowsFn = func(_ int32, f map[uint32]slCGRect) { moved = f }
	slVDRaiseWindowFn = func(_ int32, wid uint32) { raised = wid }

	pid := int32(os.Getpid()) + 1
	area := slCGRect{-393, 0, 393, 852}
	was := slCGRect{100, 80, 900, 700}
	win := slVDWindow{pid: pid, id: 42, bounds: slCGRect{-393, 0, 393, 852}}
	before := SlVDWindows{{pid: pid, id: 41, bounds: slCGRect{0, 0, 10, 10}}, {pid: pid, id: 42, bounds: was}}
	if !slVDReclaim(win, area, before) {
		t.Fatal("not reclaimed")
	}
	if moved[42] != was || raised != 42 {
		t.Fatalf("moved %v raised %d", moved, raised)
	}
}

func TestSlVDCentredFitsTheMainDisplay(t *testing.T) {
	m := slCGRect{0, 0, 1512, 982}
	got := slVDCentred(slCGRect{-393, 0, 393, 852}, m)
	if got.W != 393 || got.H != 852 || got.X != (1512.0-393)/2 || got.Y < 25 || got.Y+got.H > 982 {
		t.Fatalf("small window: %+v", got)
	}
	got = slVDCentred(slCGRect{0, 0, 3000, 2000}, m)
	if got.W > 1512 || got.H > 982-25 || got.X < 0 || got.Y < 25 {
		t.Fatalf("big window: %+v", got)
	}
}
