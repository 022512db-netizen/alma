package app

// w4_grip.go: PromptInputTextarea's resize handle (resizable, the chat
// composer's default): h-1.5 cursor-ns-resize hover:bg-muted-foreground/10
// transition-colors duration-150 above the textarea. Dragging up grows
// the textarea from its height (44 when it has none of its own) within
// [textareaMinHeight 64, textareaMaxHeight 280]; the height stays until
// an edit's resetHeight eases it back (sx_composer.go, whose fixed height
// it shares, as origin's one `height` state).

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	w4GripMinH = 64
	w4GripMaxH = 280
)

type w4GripKey struct{}

type w4GripState struct {
	dragging   bool
	key        string
	start, acc float32
	rect       ui.Rect // the handle's box, last frame (tests)
}

var w4Grips = map[*App]*w4GripState{}

// w4ComposerGrip builds the handle in place of the textarea's 4.875 top
// margin; true when it did (the caller then drops the margin).
func (a *App) w4ComposerGrip(c *ui.Context, p *theme.Palette, key string) bool {
	if a.qwQuickChat() {
		return false
	}
	g := w4Grips[a]
	if g == nil {
		g = &w4GripState{}
		w4Grips[a] = g
	}
	h := ui.Box(c.Key(w4GripKey{})).FillWidth().Height(4.875).Shrink(0).Cursor(ui.CursorResizeNS).
		Transition(colorFade(150 * time.Millisecond))
	g.rect = h.Bounds()
	if _, dy, ok := h.Dragged(); ok {
		st := &a.cmp.sxEdit
		if !g.dragging || g.key != key {
			start := float32(sxResetToH)
			if st.key == key && st.phase == 2 {
				start = st.h
			}
			g.dragging, g.key, g.start, g.acc = true, key, start, 0
		}
		g.acc += dy
		// Dragging up (a negative dy) increases the height.
		nh := min(float32(w4GripMaxH), max(float32(w4GripMinH), g.start-g.acc))
		*st = sxCmpEdit{key: key, phase: 2, h: nh}
	} else if g.dragging && !h.Pressed() {
		g.dragging = false
	}
	if h.Hovered() || g.dragging {
		h.Background(p.MutedForeground.Alpha(.1))
	}
	return true
}
