package app

// The popped-out simulator keeps the device's shape however the window is
// resized, as Electron's win.setAspectRatio(ratio, FRAME_EXTRA) does:
// Window.SetAspectRatio locks it live while the user drags (macOS
// windowWillResize:toSize:, Windows WM_SIZING, Linux size hints). Where
// the window manager ignores the hints (Wayland compositors may), the
// window is reshaped once a resize settles: the edge the user dragged
// stays and the other follows the device, the frame around it not
// counting.

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// hdtAspectSettle is how long a resize rests before the window is reshaped.
const hdtAspectSettle = 120 * time.Millisecond

// hdtSimAspect keeps sw's window the device's shape as it is resized.
func (a *App) hdtSimAspect(sw *hdtSimWin) {
	win := sw.win
	if win == nil {
		return
	}
	ls0 := sw.st.live.State()
	hdtSimLockAspect(win, float64(ls0.Width), float64(ls0.Height))
	var seq atomic.Int64
	lw, lh := win.ContentSize()
	last := [2]int{lw, lh}
	win.OnResize(func() {
		n := seq.Add(1)
		time.AfterFunc(hdtAspectSettle, func() {
			if seq.Load() != n || win.IsDestroyed() {
				return
			}
			ls := sw.st.live.State()
			cw, ch := win.ContentSize()
			w, h := hdtAspectFit(float64(ls.Width), float64(ls.Height), cw, ch, last)
			last = [2]int{w, h}
			if w != cw || h != ch {
				win.SetContentSize(w, h)
			}
		})
	})
}

// hdtAspectFit is the content size nearest cw×ch that shows a screen of
// sw×sh whole, keeping the edge that moved most since prev.
func hdtAspectFit(sw, sh float64, cw, ch int, prev [2]int) (int, int) {
	if sw <= 0 || sh <= 0 {
		sw, sh = hdtWinDefaultW, hdtWinDefaultH
	}
	ratio := sw / sh
	dw := float64(cw - 2*hdtWinSide)
	dh := float64(ch - hdtWinTop - hdtWinBottom)
	if dw <= 0 || dh <= 0 {
		return cw, ch
	}
	if math.Abs(float64(cw-prev[0])) >= math.Abs(float64(ch-prev[1])) {
		dh = dw / ratio
	} else {
		dw = dh * ratio
	}
	// MIN_EDGE on the short side, as the window's minimum size.
	if short := math.Min(dw, dh); short < hdtWinMinEdge {
		dw, dh = dw*hdtWinMinEdge/short, dh*hdtWinMinEdge/short
	}
	w := int(math.Round(dw)) + 2*hdtWinSide
	h := int(math.Round(dh)) + hdtWinTop + hdtWinBottom
	if hdtAbsInt(w-cw) <= 1 && hdtAbsInt(h-ch) <= 1 {
		return cw, ch
	}
	return w, h
}

func hdtAbsInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// hdtSimLockAspect locks win to a screen of w×h (simulator-window-shape):
// the ratio less the frame, and the minimum size of MIN_EDGE on the short
// side.
func hdtSimLockAspect(win *mygo.Window, w, h float64) {
	if w <= 0 || h <= 0 {
		w, h = hdtWinDefaultW, hdtWinDefaultH
	}
	ratio := w / h
	extraW, extraH := 2*hdtWinSide, hdtWinTop+hdtWinBottom
	win.SetAspectRatio(ratio, extraW, extraH)
	if ratio >= 1 {
		win.SetMinimumSize(int(math.Round(hdtWinMinEdge*ratio))+extraW, hdtWinMinEdge+extraH)
	} else {
		win.SetMinimumSize(hdtWinMinEdge+extraW, int(math.Round(hdtWinMinEdge/ratio))+extraH)
	}
}
