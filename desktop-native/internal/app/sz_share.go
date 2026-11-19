package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Share preview is react-zoom-pan-pinch 3.7.0's TransformWrapper as
// ShareWindow.tsx sets it up: initialScale 0.5, minScale 0.1, maxScale 2,
// centerOnInit, limitToBounds (the default), smooth wheel zoom. Its
// TransformComponent content is the whole wrapper (!w-full !h-full) with
// the image centred in it, so pan is kept in the wrapper's bounds at the
// wrapper's size times the scale.
//
//   - Wheel: scrolls the preview (pans it), so a long conversation can be
//     read top to bottom; with Cmd/Ctrl held it zooms instead, scale +=
//     ±0.001·|deltaY| (wheel.smoothStep), rounded to 3 decimals, at once,
//     about the pointer. (The reference zooms on a bare wheel, so a
//     two-finger scroll on a trackpad only zoomed in and the bottom of
//     the image moved further out of reach.)
//   - Pinch: scale × pinch, at once, about the pinch.
//   - zoomIn/zoomOut: scale·e^(±0.5) about the view centre, 300ms.
//   - resetTransform: back to 0.5 centred, 200ms.
//   - Drag: pans, up to 100px past the bounds (alignmentAnimation sizeX/Y),
//     springing back in 200ms on release.
//
// The bounds (szPanRange) are the library's, widened to the image: its
// content box is only the wrapper's size, so an image taller than the
// wrapper could never be panned far enough to show its bottom, and the
// more it was zoomed the more of it stayed out of reach.
//
// Every animation is the library's "easeOut", which is in fact
// -cos(πt)/2 + 0.5.
const (
	szShareSmoothStep = 0.001
	szShareButtonStep = 0.5
	szShareButtonTime = 300 * time.Millisecond
	szShareResetTime  = 200 * time.Millisecond
	szShareAlignTime  = 200 * time.Millisecond
	szShareAlignPad   = 100
)

func szShareEase(t float32) float32 {
	return float32(-math.Cos(float64(t)*math.Pi)/2 + 0.5)
}

// szShareState is the Share window's zoom tween and its toaster.
type szShareState struct {
	init     bool
	jump     bool          // the next frame shows the targets at once
	dur      time.Duration // how long the targets take to reach
	z, x, y  float32       // shown last frame
	bw, bh   float32       // the wrapper, as last laid out
	dragging bool

	toasts []*toastItem
	seq    int
	tick   time.Time
	hover  bool
}

type (
	szShZ struct{}
	szShX struct{}
	szShY struct{}
)

func szRound3(v float32) float32 { return float32(math.Round(float64(v)*1000) / 1000) }

// szBounds is how far pan may go from centred at scale z.
func (s *qwShare) szBounds(z float32) (bx, by float32) {
	return szAbs32(s.sz.bw-s.sz.bw*z) / 2, szAbs32(s.sz.bh-s.sz.bh*z) / 2
}

func szAbs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func szClamp32(v, lo, hi float32) float32 { return min(hi, max(lo, v)) }

// szPanRange is where pan may go at scale z on each axis: szBounds, widened
// so that an image bigger than the wrapper can be brought into view edge
// to edge. The image's centre sits at the pan plus r1SharePinY.
func (s *qwShare) szPanRange(z float32) (lx, hx, ly, hy float32) {
	bx, by := s.szBounds(z)
	lx, hx, ly, hy = -bx, bx, -by, by
	if ox := (s.bmpW*z - s.sz.bw) / 2; ox > 0 {
		lx, hx = min(lx, -ox), max(hx, ox)
	}
	if oy := (s.bmpH*z - s.sz.bh) / 2; oy > 0 {
		pin := r1SharePinY(s, z)
		ly, hy = min(ly, -oy-pin), max(hy, oy-pin)
	}
	return
}

// szZoomAt sets scale z about the point (mx, my) of the wrapper, measured
// from its centre, keeping that point under the pointer.
func (s *qwShare) szZoomAt(z, mx, my float32, d time.Duration) {
	z = szClamp32(z, qwShareMinZoom, qwShareMaxZoom)
	from := s.sz.z
	if from <= 0 {
		from = s.zoom
	}
	k := z / from
	x := mx - (mx-s.sz.x)*k
	y := my - (my-s.sz.y)*k
	lx, hx, ly, hy := s.szPanRange(z)
	s.zoom, s.panX, s.panY = z, szClamp32(x, lx, hx), szClamp32(y, ly, hy)
	s.sz.dur = d
	s.sz.jump = d == 0
}

// szInput wires the wrapper's wheel, pinch and drag.
func (s *qwShare) szInput(box ui.Element) {
	if b := box.Bounds(); b.W > 0 {
		s.sz.bw, s.sz.bh = b.W, b.H
	}
	box.HandleInput(func(ev ui.InputEvent) bool {
		mx, my := ev.X-s.sz.bw/2, ev.Y-s.sz.bh/2
		switch ev.Kind {
		case ui.InputScroll:
			if ev.Mods&(ui.Ctrl|ui.Super) == 0 {
				if ev.DX == 0 && ev.DY == 0 {
					return false
				}
				lx, hx, ly, hy := s.szPanRange(s.zoom)
				s.panX = szClamp32(s.panX-ev.DX, lx, hx)
				s.panY = szClamp32(s.panY-ev.DY, ly, hy)
				s.sz.dur, s.sz.jump = 0, true
				return true
			}
			if ev.DY == 0 {
				return false
			}
			step := float32(szShareSmoothStep) * szAbs32(ev.DY)
			if ev.DY > 0 {
				step = -step
			}
			s.szZoomAt(szRound3(s.sz.z+step), mx, my, 0)
			return true
		case ui.InputZoom:
			s.szZoomAt(szRound3(s.sz.z*ev.Scale), mx, my, 0)
			return true
		}
		return false
	})
	if dx, dy, ok := box.Dragged(); ok {
		s.fa3FlingMove(box, dx, dy) // fa3_share_fling.go
		s.sz.dragging = true
		lx, hx, ly, hy := s.szPanRange(s.sz.z)
		s.panX = szClamp32(s.sz.x+dx, lx-szShareAlignPad, hx+szShareAlignPad)
		s.panY = szClamp32(s.sz.y+dy, ly-szShareAlignPad, hy+szShareAlignPad)
		s.sz.dur, s.sz.jump = 0, true
	} else if s.sz.dragging && !box.Dragging() {
		s.sz.dragging = false
		if s.fa3FlingRelease(box) { // fa3_share_fling.go: the release glides
			return
		}
		lx, hx, ly, hy := s.szPanRange(s.zoom)
		s.panX, s.panY = szClamp32(s.panX, lx, hx), szClamp32(s.panY, ly, hy)
		s.sz.dur = szShareAlignTime
	}
}

// szButtonZoom is zoomIn() (dir 1) and zoomOut() (dir -1).
func (s *qwShare) szButtonZoom(dir float32) {
	z := szRound3(s.sz.z * float32(math.Exp(float64(dir*szShareButtonStep))))
	s.szZoomAt(z, 0, 0, szShareButtonTime)
}

// szReset is resetTransform().
func (s *qwShare) szReset() {
	s.zoom, s.panX, s.panY = qwShareInitZoom, 0, 0
	s.sz.dur, s.sz.jump = szShareResetTime, false
}

// szUnmounted is the wrapper going away (no messages selected): it mounts
// again at its initial transform.
func (s *qwShare) szUnmounted() {
	s.zoom, s.panX, s.panY = qwShareInitZoom, 0, 0
	s.sz.init = false
	s.sz.z, s.sz.x, s.sz.y = qwShareInitZoom, 0, 0
}

// szShow returns the scale and pan to draw the image at this frame.
func (s *qwShare) szShow(img ui.Element) (z, x, y float32) {
	if !s.sz.init || s.sz.jump {
		img.Jump(szShZ{}, s.zoom)
		img.Jump(szShX{}, s.panX)
		img.Jump(szShY{}, s.panY)
		s.sz.init, s.sz.jump = true, false
	}
	d := max(s.sz.dur, time.Millisecond)
	z = img.AnimateWith(szShZ{}, s.zoom, d, szShareEase)
	x = img.AnimateWith(szShX{}, s.panX, d, szShareEase)
	y = img.AnimateWith(szShY{}, s.panY, d, szShareEase)
	s.sz.z, s.sz.x, s.sz.y = z, x, y
	return
}

// szNotify is the window's toast.success / toast.error.
func (s *qwShare) szNotify(msg string, ok bool) {
	k := toastError
	if ok {
		k = toastSuccess
	}
	if len(s.sz.toasts) == 0 {
		s.sz.tick = time.Time{}
	}
	s.sz.seq++
	it := &toastItem{id: s.sz.seq, kind: k, title: msg, left: toastLifetime}
	s.sz.toasts = append([]*toastItem{it}, s.sz.toasts...)
}

// szShareToaster is share.tsx's <Toaster position="top-center"/>: the
// app's sonner toaster (toast.go), run over the Share window's own toasts.
func (a *App) szShareToaster(c *ui.Context, p *theme.Palette, s *qwShare) {
	ts, seq, tick, hov := a.toasts, a.toastSeq, a.toastTick, a.toastHover
	a.toasts, a.toastSeq, a.toastTick, a.toastHover = s.sz.toasts, s.sz.seq, s.sz.tick, s.sz.hover
	a.toaster(c, p)
	s.sz.toasts, s.sz.seq, s.sz.tick, s.sz.hover = a.toasts, a.toastSeq, a.toastTick, a.toastHover
	a.toasts, a.toastSeq, a.toastTick, a.toastHover = ts, seq, tick, hov
}

// szToastAbove is the summed height and count of the live toasts in front
// of toasts[i], which toaster lays out before it although it paints them
// after it.
func szToastAbove(toasts []*toastItem, i int) (before float32, live int) {
	for _, it := range toasts[:i] {
		if !it.removed.IsZero() {
			continue
		}
		own := it.h
		if own == 0 {
			own = it.estimate()
		}
		before += own
		live++
	}
	return
}
