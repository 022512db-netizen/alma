package app

// ux_imgsliver: a very tall image keeps a box you can see and click
// (after T3Code #38558, where a lone tall or wide image in a message now
// shows whole instead of cropped). Alma already kept the whole picture,
// scaled to the height cap, but a long scrolled screenshot (1080×20000)
// held to 60vh came out a few points wide: a sliver nobody could read
// or hit. Such an image now gets a box at least msgImgMinW wide, the
// whole picture contained in it on a muted ground, never cropped.

const msgImgMinW = 96 // T3's min-w-24

// msgImgBox is the size an image of w×h is laid out at under the height
// cap maxH (0: none), and whether it is a sliver widened to msgImgMinW.
// An image narrower than that by nature is boxed at its own width.
func msgImgBox(w, h, maxH float32) (float32, float32, bool) {
	if maxH <= 0 || h <= maxH {
		return w, h, false
	}
	sw, minW := w*maxH/h, min(w, msgImgMinW)
	if sw >= minW {
		return sw, maxH, false
	}
	return minW, maxH, true
}
