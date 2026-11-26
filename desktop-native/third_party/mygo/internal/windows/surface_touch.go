//go:build windows && (amd64 || arm64)

package windows

import (
	"math"
	"time"
	"unsafe"

	"github.com/egoist/mygo/internal/platform"
)

// Fingers on a touchscreen, and the touches a remote desktop injects, come
// as WM_POINTER messages, which DefWindowProc made a mouse of: the first
// finger pressed where it landed and selected text as it moved, and
// scrolled nothing (alma patch: touch scrolling). The surface takes the
// touches instead and gives them to a platform.TouchGesture: a swipe
// scrolls the content under it as a touchpad does and coasts on after a
// flick, a tap clicks as the mouse would, through the mouse's messages,
// so that a web view under it takes it the same. A pen, and the mouse,
// stay as Windows makes them; so do touches landing on a web view that
// scrolls itself, which Windows hands it as its mouse.

var procGetPointerType = user32.NewProc("GetPointerType")

const (
	wmPointerUpdate         = 0x0245
	wmPointerDown           = 0x0246
	wmPointerUp             = 0x0247
	wmPointerCaptureChanged = 0x024C

	ptTouch = 2 // POINTER_INPUT_TYPE's PT_TOUCH

	// POINTER_MESSAGE_FLAG_CANCELED, in the high word of wParam.
	pointerFlagCanceled = 0x8000

	timerTouchCoast = 4  // the surface's timer that moves coasting content
	touchCoastMs    = 10 // as often as the timer goes, at most a refresh
)

// touchMessage handles a WM_POINTER message of a finger, and reports
// whether it did; it leaves the pen's and the mouse's to DefWindowProc.
func (s *surface) touchMessage(hwnd uintptr, m uint32, wp, lp uintptr) (uintptr, bool) {
	id := uint32(loword(wp))
	if m == wmPointerDown {
		if !touchPointer(id) {
			return 0, false
		}
		pt := point{int32(int16(loword(lp))), int32(int16(hiword(lp)))}
		procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
		x, y := s.toDIP(pt.X), s.toDIP(pt.Y)
		if s.layer != nil {
			if v := s.webViewAt(x, y); v != nil && !v.opts.ScrollToContainer {
				// A page scrolls itself: it takes the finger as the mouse
				// Windows makes of it, as it did.
				s.touchPassed = append(s.touchPassed, id)
				return 0, false
			}
		}
		s.touchSend(s.touch.Begin(uint64(id), x, y, time.Now()))
		procKillTimer.Call(hwnd, timerTouchCoast)
		return 0, true
	}
	for i, p := range s.touchPassed {
		if p == id {
			if m == wmPointerUp || m == wmPointerCaptureChanged {
				s.touchPassed = append(s.touchPassed[:i], s.touchPassed[i+1:]...)
			}
			return 0, false
		}
	}
	if !s.touch.Has(uint64(id)) {
		return 0, false // a pen, or the mouse
	}
	now := time.Now()
	switch m {
	case wmPointerUpdate:
		pt := point{int32(int16(loword(lp))), int32(int16(hiword(lp)))}
		procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
		s.touchSend(s.touch.Move(uint64(id), s.toDIP(pt.X), s.toDIP(pt.Y), now))
	case wmPointerUp:
		pt := point{int32(int16(loword(lp))), int32(int16(hiword(lp)))}
		procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
		canceled := hiword(wp)&pointerFlagCanceled != 0
		s.touchSend(s.touch.End(uint64(id), s.toDIP(pt.X), s.toDIP(pt.Y), now, canceled))
	case wmPointerCaptureChanged:
		// Another window took the finger: its gesture ends where it was.
		s.touchSend(s.touch.End(uint64(id), 0, 0, now, true))
	}
	if s.touch.Coasting() {
		procSetTimer.Call(hwnd, timerTouchCoast, touchCoastMs, 0)
	}
	return 0, true
}

// touchCoast moves content coasting after a flick on, at the coasting
// timer.
func (s *surface) touchCoast(hwnd uintptr) {
	s.touchSend(s.touch.Coast(time.Now()))
	if !s.touch.Coasting() {
		procKillTimer.Call(hwnd, timerTouchCoast)
	}
}

// touchPointer reports whether pointer id is a finger, or a touch a remote
// desktop injected.
func touchPointer(id uint32) bool {
	if !has(procGetPointerType) {
		return false // before Windows 8, which sends no WM_POINTER
	}
	var typ uint32
	r, _, _ := procGetPointerType.Call(uintptr(id), uintptr(unsafe.Pointer(&typ)))
	return r != 0 && typ == ptTouch
}

// touchSend sends the events of the touch gesture: its scrolls, zooms and
// leaving as they are, and its taps as the mouse's messages, which focus
// the surface, count double clicks and reach a web view under the tap.
func (s *surface) touchSend(evs []platform.SurfaceEvent) {
	for _, ev := range evs {
		switch ev.Kind {
		case platform.PointerDown, platform.PointerUp:
			var m uint32
			var keys uintptr
			switch {
			case ev.Kind == platform.PointerDown && ev.Button == 1:
				m, keys = wmRButtonDown, 0x0002 // MK_RBUTTON
			case ev.Kind == platform.PointerDown:
				m, keys = wmLButtonDown, 0x0001 // MK_LBUTTON
			case ev.Button == 1:
				m = wmRButtonUp
			default:
				m = wmLButtonUp
			}
			scale := float64(s.dpi()) / 96
			x, y := int32(math.Round(ev.X*scale)), int32(math.Round(ev.Y*scale))
			lp := uintptr(uint16(int16(x))) | uintptr(uint16(int16(y)))<<16
			s.tapping = true
			if _, ok := s.message(s.hwnd, m, keys, lp); !ok {
				procDefWindowProcW.Call(s.hwnd, uintptr(m), keys, lp)
			}
			s.tapping = false
		case platform.PointerLeave:
			s.mouseLeft()
			ev.Mods = mods()
			s.send(ev)
		default:
			ev.Mods = mods()
			s.send(ev)
		}
	}
}
