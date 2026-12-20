package app

import (
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// sxCmpEdit is PromptInputTextarea's custom height around an edit
// (Chat.tsx handleEditRequest): Edit focuses the textarea, puts the caret
// at the end and calls adjustToContent, which fixes the height at the text's
// (at least 64 as Chromium measures one line, at most 400 and the
// composer's room) until the edit is sent or cancelled. resetHeight then
// eases it back (transition-[height] duration-200 ease-out, toward 44 under
// min-h-16, two frames after the call).
type sxCmpEdit struct {
	key     string
	phase   int // 1: grow to the text this frame, 2: fixed, 3: resetting
	focus   bool
	h, from float32
	resetAt time.Time
}

const (
	sxEditMinH   = 64  // adjustToContent of one line, as Chromium measures it
	sxEditMaxH   = 400 // DEFAULT_MAX_HEIGHT
	sxResetToH   = 44  // DEFAULT_HEIGHT
	sxRestH      = 52  // min-h-16
	sxResetDur   = 200 * time.Millisecond
	sxResetDelay = 2 * time.Second / 120 // the two rAFs before the transition
)

// sxEditStart runs after msgStartEdit filled the composer with text.
func (a *App) sxEditStart(threadID, text string) {
	a.cmp.caret, a.cmp.caretKey = utf8.RuneCountInString(text), threadID
	a.cmp.sxEdit = sxCmpEdit{key: threadID, phase: 1, focus: true}
}

// sxEditEnd is resetHeight, on sending or cancelling the edit.
func (a *App) sxEditEnd(threadID string) {
	st := &a.cmp.sxEdit
	if st.key != threadID || st.phase == 0 {
		return
	}
	if st.phase != 2 || st.h <= sxRestH {
		*st = sxCmpEdit{}
		return
	}
	st.phase, st.from, st.resetAt = 3, st.h, time.Time{}
}

// sxEditHeight sizes the composer's textarea ta of thread key.
func (a *App) sxEditHeight(c *ui.Context, ta ui.Element, key string) {
	st := &a.cmp.sxEdit
	if st.key != key || st.phase == 0 {
		return
	}
	switch st.phase {
	case 1:
		if st.focus {
			ta.Focus()
			st.focus = false
		}
		hi := float32(w4GripMaxH) // ChatComposer's textareaMaxHeight (z5)
		ta.Lines(2, max(2, int((hi-19.5)/(lhSm*textSm)))).MinHeight(sxEditMinH)
		if b := ta.LayoutBounds(); b.H >= sxEditMinH-0.5 {
			st.h, st.phase = b.H, 2
		}
		c.AnimationFrame() // the next frame's layout measures it
	case 2:
		ta.Height(st.h)
	case 3:
		now := c.Now()
		if st.resetAt.IsZero() {
			st.resetAt = now
		}
		t := float32(now.Sub(st.resetAt)-sxResetDelay) / float32(sxResetDur)
		if t >= 1 {
			*st = sxCmpEdit{}
			return
		}
		t = max(t, 0)
		h := st.from + (sxResetToH-st.from)*twEaseOut(t)
		ta.Height(max(h, sxRestH))
		c.AnimationFrame()
	}
}
