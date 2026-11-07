package app

// The composer caret on typing (m1), as prompt-input.tsx's onChange and
// updateCaretPosition play it:
//
//   - fast typing (< 120ms since the last input), a keystroke-sized edit
//     (|Δlength| <= MAX_PREDICTED_CARET_CHARS = 2, not 0) that keeps the line
//     count: predictCaretMove snaps the caret with no trail;
//   - otherwise (the first keystroke, typing slowly, a paste) the caret
//     leaves a trail and, unless a caret key (Backspace/Delete are) set
//     keyboardCaretMoveRef, glides the 120ms transform transition.
//
// A shrink is taken for Backspace/Delete (snap, trail); a line change
// snaps in czCaretState.move as before.

import (
	"strings"
	"sync"
	"time"
)

const (
	m1CaretFastTyping = 120 * time.Millisecond
	m1CaretPredictMax = 2
)

var (
	m1CaretInputMu sync.Mutex
	m1CaretInputAt = map[*czCaretState]time.Time{} // lastInputTimeRef
)

// m1CaretTypedMove is how the caret of s moves when its text goes from
// old to text at now.
func m1CaretTypedMove(s *czCaretState, old, text string, now time.Time) czCaretMove {
	m1CaretInputMu.Lock()
	last := m1CaretInputAt[s]
	m1CaretInputAt[s] = now
	m1CaretInputMu.Unlock()
	since := now.Sub(last)
	fast := !last.IsZero() && since > 0 && since < m1CaretFastTyping
	d := len([]rune(text)) - len([]rune(old))
	small := d != 0 && d <= m1CaretPredictMax && d >= -m1CaretPredictMax
	lines := strings.Count(old, "\n") != strings.Count(text, "\n")
	switch {
	case fast && small && !lines:
		return czMoveTyped
	case d < 0:
		return czMoveKey
	default:
		return czMovePointer
	}
}
