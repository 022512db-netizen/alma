package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// z5ProjDragOpacity is the dragged project header's opacity-40 under the
// header's transition-all duration-200: the header fades to 0.4 in the
// list while the drag copy (Chromium's drag image, painted at
// kDragImageAlpha 0.75 from the element as it was, not at the 0.4) follows
// the pointer, as in Electron; on drop it fades back.
func z5ProjDragOpacity(h ui.Element, dragged bool) {
	target := float32(1)
	if dragged {
		target = 0.4
	}
	if op := h.AnimateWith("z5-proj-drag-op", target, 200*time.Millisecond, twDefault); op < 1 {
		h.Opacity(op)
	}
}
