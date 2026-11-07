//go:build darwin

package darwin

import "github.com/egoist/mygo/internal/platform"

// vibrancyRegion is the part of the content view the material is cut to;
// the zero value, as a window starts, is all of it.
type vibrancyRegion struct {
	set bool
	platform.VibrancyRegion
}

// SetVibrancyRegion cuts the material to r (mygo.Window.SetVibrancyRegion).
func (w *window) SetVibrancyRegion(r platform.VibrancyRegion) {
	if w.closed {
		return
	}
	next := vibrancyRegion{set: !r.Whole, VibrancyRegion: r}
	if next == w.region {
		return
	}
	w.region = next
	withPool(w.placeEffect)
}

// placeEffect lays the material over the region, or the whole content
// view, and rounds it to the region's corners or the window's.
func (w *window) placeEffect() {
	if w.effect == 0 {
		return
	}
	r := w.region
	if !r.set {
		msgSetRect(w.effect, sel("setFrame:"), msgRect(w.view, sel("bounds")))
		send(w.effect, "setAutoresizingMask:", nsViewWidthHeightSizable)
		msgSetFloat(w.effect, sel("setAlphaValue:"), 1)
		send(w.effect, "setHidden:", 0)
		// Square again, unless the window is rounded (roundEffect).
		if w.glass {
			msgSetFloat(w.effect, sel("setCornerRadius:"), 0)
		} else if l := send(w.effect, "layer"); l != 0 {
			msgSetFloat(l, sel("setCornerRadius:"), 0)
		}
		w.roundEffect()
		return
	}
	hidden := r.Width <= 0 || r.Height <= 0 || r.Opacity <= 0
	send(w.effect, "setHidden:", boolArg(hidden))
	if hidden {
		return
	}
	y := r.Y
	if !sendBool(w.view, "isFlipped") {
		y = msgRect(w.view, sel("bounds")).Size.Height - r.Y - r.Height
	}
	msgSetRect(w.effect, sel("setFrame:"), NSRect{Origin: NSPoint{X: r.X, Y: y}, Size: NSSize{Width: r.Width, Height: r.Height}})
	// Keeps its distance from the top as the window grows.
	send(w.effect, "setAutoresizingMask:", nsViewMinYMargin)
	msgSetFloat(w.effect, sel("setAlphaValue:"), min(r.Opacity, 1))
	if w.glass {
		msgSetFloat(w.effect, sel("setCornerRadius:"), r.Radius)
		return
	}
	send(w.effect, "setWantsLayer:", 1)
	el := send(w.effect, "layer")
	msgSetFloat(el, sel("setCornerRadius:"), r.Radius)
	send(el, "setCornerCurve:", uintptr(nsString("continuous")))
	send(el, "setMasksToBounds:", 1)
}
