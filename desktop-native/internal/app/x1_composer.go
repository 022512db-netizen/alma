package app

// The composer textarea's own height, as PromptInputTextarea gives it with
// no custom height (`field-sizing-content max-h-[6lh]` over the Textarea's
// min-h-16): as high as its text from 52 (two lines) up to six line
// heights, 97.5 with the p-3 padding (border-box), past which it scrolls.
// Measured on origin (Chromium, 1280x800 and 1280x1200): 1-2 lines 52,
// 3 lines 68.25, 4 lines 84.5, 5 lines and more 97.5. DEFAULT_MAX_HEIGHT
// (400) and textareaMaxHeight (280) bound only a custom height: Edit's
// adjustToContent and the grip (sx_composer.go, w4_grip.go), which drop
// the max-h-[6lh] (hasCustomHeight).

import "github.com/egoist/mygo/ui"

const x1ComposerMaxH = 6 * lhSm * textSm // 6lh, border-box

// x1ComposerRect is the chat composer textarea's box, last frame (tests).
var x1ComposerRect = map[*App]ui.Rect{}

// x1ComposerHeight caps the textarea ta of composer key at 6lh unless it
// has a custom height.
func (a *App) x1ComposerHeight(ta ui.Element, key string) {
	x1ComposerRect[a] = ta.Bounds()
	if a.qwQuickChat() {
		return // QuickChat: its own min-h-[3rem] max-h-[4rem]
	}
	if st := &a.cmp.sxEdit; st.key == key && st.phase != 0 {
		return
	}
	ta.MaxHeight(x1ComposerMaxH)
}
