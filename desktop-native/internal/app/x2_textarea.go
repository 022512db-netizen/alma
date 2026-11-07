package app

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Settings textareas carry Chromium's UA resizer, as the runner's do
// (fx_patextarea.go): ui/textarea.tsx leaves textarea's default resize
// alone, so every shadcn Textarea without resize-none shows the grip in its
// bottom-right corner, and dragging it sets the box's height, which then
// wins over field-sizing-content (min-height still holds). Plugins' and
// NewProviders' raw resize-none areas stay without one.

type x2TaGripKey struct{}

type x2TaGripSt struct {
	h, startH, dy float32 // h 0: sized by its content (or its own Height)
	resizing      bool
}

// x2TaInner is set while x2TaGrip (or x2TaNoGrip) builds the textarea, so
// a helper that wraps itself through x2TaGrip builds its plain body then.
var x2TaInner bool

// x2TaNoGrip builds a helper's textarea without the shared grip, for a
// caller that draws its own (fxPaTextarea).
func x2TaNoGrip(build func() ui.Element) ui.Element {
	prev := x2TaInner
	x2TaInner = true
	defer func() { x2TaInner = prev }()
	return build()
}

// x2TaGrip lays build's textarea out in a full-width wrapper (taking c's
// key) with the resizer over its bottom-right corner, and returns the
// textarea for the caller to go on styling. minH floors a drag.
func x2TaGrip(c *ui.Context, p *theme.Palette, minH float32, build func() ui.Element) ui.Element {
	var in ui.Element
	wrap := ui.Column(c).FillWidth()
	st := ui.Local(wrap, x2TaGripKey{}, func() x2TaGripSt { return x2TaGripSt{} })
	wrap.Children(func() {
		in = x2TaNoGrip(build)
		if st.h > 0 {
			in.Height(st.h)
		}
		grip := ui.Box(c.Key("x2-ta-grip")).Absolute().Right(1).Bottom(1).Size(12, 12).Justify(ui.Center).AlignItems(ui.Center).
			Cursor(ui.CursorResizeNWSE).Label("Resize")
		col := ui.RGBA(0, 0, 0, 0.45)
		if p.Dark {
			col = ui.RGBA(255, 255, 255, 0.45)
		}
		grip.Children(func() { ui.Icon(c, fxPaGrip).Size(10, 10).TextColor(col) })
		if _, dy, ok := grip.Dragged(); ok {
			if !st.resizing {
				st.resizing, st.dy = true, 0
				st.startH = in.Bounds().H
			}
			st.dy += dy
			st.h = max(minH, 16, st.startH+st.dy)
		}
		if _, _, ended := grip.DragEnded(); ended {
			st.resizing = false
		}
	})
	return in
}

// x2TaLines is a field-sizing-content textarea's line cap: n, or unbounded
// when n is 0 (Lines(1, 0) would fall back to the paragraph count).
func x2TaLines(n int) int {
	if n <= 0 {
		return 1000
	}
	return n
}

// x2TaArea is a bare TextAreaBase h tall with the resizer.
func x2TaArea(c *ui.Context, p *theme.Palette, v *string, h float32) ui.Element {
	return x2TaGrip(c, p, 0, func() ui.Element { return ui.TextAreaBase(c, v).Height(h) })
}
