//go:build windows && (amd64 || arm64)

package windows

import (
	"testing"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// A window the user cannot move (Movable false) is still placed by the
// app: its moves are not stopped, only the user's drags are.
func TestUnmovableWindowIsPlacedButNotDragged(t *testing.T) {
	hwnd := createWindow(0, "STATIC", "unmovable", wsPopup, 100, 100, 200, 150, 0)
	if hwnd == 0 {
		t.Skip("no window")
	}
	defer procDestroyWindow.Call(hwnd)
	w := &window{b: &Backend{}, opts: &platform.WindowOptions{}, hwnd: hwnd}

	pos := windowPos{HWnd: hwnd, X: 1585, Y: 12, CX: 400, CY: 320}
	if _, ok := w.message(wmWindowPosChanging, 0, uintptr(unsafe.Pointer(&pos))); ok {
		t.Error("WM_WINDOWPOSCHANGING was handled; the default must run")
	}
	if pos.Flags&swpNoMove != 0 || pos.X != 1585 || pos.Y != 12 {
		t.Errorf("a move by the app was stopped: %+v", pos)
	}

	var cur rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&cur)))
	drag := rect{cur.Left + 50, cur.Top + 40, cur.Right + 50, cur.Bottom + 40}
	if r, ok := w.message(wmMoving, 0, uintptr(unsafe.Pointer(&drag))); !ok || r != 1 {
		t.Errorf("WM_MOVING = %d, %v; want 1, true", r, ok)
	}
	if drag != cur {
		t.Errorf("a drag moved the window to %+v, want it kept at %+v", drag, cur)
	}

	w.movable = true
	drag = rect{cur.Left + 50, cur.Top + 40, cur.Right + 50, cur.Bottom + 40}
	if _, ok := w.message(wmMoving, 0, uintptr(unsafe.Pointer(&drag))); ok {
		t.Error("a movable window's drag was handled")
	}
}

// A clear frameless window (a toast) gets no frame of DWM's; a flyout
// keeps its rounded one.
func TestClearFrame(t *testing.T) {
	clear := platform.WindowOptions{Frameless: true, Transparent: true, Surface: true}
	flyout := clear
	flyout.Flyout = &platform.Flyout{}
	opaque := clear
	opaque.Transparent = false
	for _, c := range []struct {
		name       string
		o          platform.WindowOptions
		noRedirect bool
		want       bool
	}{
		{"clear", clear, true, true},
		{"with a redirection bitmap", clear, false, false},
		{"flyout", flyout, true, false},
		{"opaque", opaque, true, false},
	} {
		w := &window{opts: &c.o, noRedirect: c.noRedirect}
		if got := w.clearFrame(); got != c.want {
			t.Errorf("%s: clearFrame = %v, want %v", c.name, got, c.want)
		}
	}
}
