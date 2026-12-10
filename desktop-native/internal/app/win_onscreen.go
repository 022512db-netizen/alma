package app

import "github.com/egoist/mygo"

// A window is restored where it was saved only when that place still shows
// (mygo's placeRestored), but a window that was already open kept its
// place when the displays changed under it: a display unplugged, the
// resolution lowered, or a Remote Desktop session that brought its own
// smaller screen. Bringing Alma forward (opening it again, the tray, a
// link) then showed and focused a window nobody could see, and Alma looked
// as if it never opened (Discord: EC). The main window is now put back in
// the middle of the primary display whenever it is brought forward or the
// displays change and too little of it is left on any of them.

// winOnScreenMin is how much of a window must stay on a display's work
// area for it to count as reachable: enough to see it and grab its edge.
const winOnScreenMinW, winOnScreenMinH = 120, 60

// winOffScreen reports whether too little of b is on any work area.
func winOffScreen(b mygo.Rectangle, displays []mygo.Display) bool {
	if len(displays) == 0 || b.Width <= 0 || b.Height <= 0 {
		return false
	}
	for _, d := range displays {
		wa := d.WorkArea
		w := min(wa.X+wa.Width, b.X+b.Width) - max(wa.X, b.X)
		h := min(wa.Y+wa.Height, b.Y+b.Height) - max(wa.Y, b.Y)
		if w >= min(winOnScreenMinW, b.Width) && h >= min(winOnScreenMinH, b.Height) {
			return false
		}
	}
	return true
}

// winBringOnScreen centers w on the primary display when it is out of
// sight, at a size that fits there.
func winBringOnScreen(w *mygo.Window) {
	if w == nil || w.IsDestroyed() || w.IsMinimized() || w.IsFullScreen() {
		return
	}
	displays := mygo.Screen.Displays()
	b := w.Bounds()
	if !winOffScreen(b, displays) {
		return
	}
	wa := mygo.Screen.PrimaryDisplay().WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		return
	}
	if w.IsMaximized() {
		w.Unmaximize()
	}
	nw, nh := min(b.Width, wa.Width*9/10), min(b.Height, wa.Height*9/10)
	w.SetBounds(mygo.Rectangle{X: wa.X + (wa.Width-nw)/2, Y: wa.Y + (wa.Height-nh)/2, Width: nw, Height: nh})
}
