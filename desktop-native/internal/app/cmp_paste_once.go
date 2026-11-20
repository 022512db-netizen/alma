package app

import (
	"crypto/sha256"
	"time"
)

// One paste attaches once (Lifesign: an image pasted into a new chat came
// out as two identical attachments). On macOS a Cmd+V can reach the
// composer more than once: the Edit menu's Paste (sent to the focused
// field) and the redirect of a paste with no field focused
// (ux13_typefocus.go) are separate routes, and the field's paste makes the
// frame build again. Text pasted twice would show; an attachment did, as a
// second chip. So a paste of the same clipboard content into the same
// composer within cmpPasteWindow is the same paste.

// cmpPasteWindow is shorter than two deliberate presses of Cmd+V.
var cmpPasteWindow = 400 * time.Millisecond

// cmpPasteNow is the clock the window is measured by (a test sets it).
var cmpPasteNow = time.Now

type cmpPasteMark struct {
	key string
	sum [sha256.Size]byte
	at  time.Time
}

// cmpPasteAgain reports whether pasting data into the composer of key
// repeats the paste just taken, and otherwise records this one.
func (a *App) cmpPasteAgain(key string, data []byte) bool {
	now, sum := cmpPasteNow(), sha256.Sum256(data)
	last := a.cmp.paste
	if !last.at.IsZero() && last.key == key && last.sum == sum && now.Sub(last.at) >= 0 && now.Sub(last.at) < cmpPasteWindow {
		return true
	}
	a.cmp.paste = cmpPasteMark{key: key, sum: sum, at: now}
	return false
}
