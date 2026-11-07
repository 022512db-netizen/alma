package app

// w1_selection.go: a thread mention turn's translation on the dock's @
// page reads in place (the pill is w5_select.go's).

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w1MentSel is where the @ page's body sat last frame. The pill itself is
// w5_select.go's (registered selection scopes).
type w1MentSel struct {
	rect ui.Rect
	at   time.Time
}

var (
	w1MentSels   = map[*App]*w1MentSel{}
	w1MentSelsMu sync.Mutex
)

func (a *App) w1Sel() *w1MentSel {
	w1MentSelsMu.Lock()
	defer w1MentSelsMu.Unlock()
	s := w1MentSels[a]
	if s == nil {
		s = &w1MentSel{}
		w1MentSels[a] = s
	}
	return s
}

// w1MentBody records the @ page's body (a selection source) this frame.
func (a *App) w1MentBody(e ui.Element) {
	s := a.w1Sel()
	s.rect, s.at = e.Bounds(), time.Now()
}

// w1MentionTxBlock draws a thread mention turn's translated paragraphs in
// place, as the chat's (msgSelectionOptions).
func (a *App) w1MentionTxBlock(p *theme.Palette, o *markdown.Options) {
	a.x1TxReplace(p, o, a.x1TxOwnerID) // x1_translate.go: by the turn's message (e1_mentions.go)
}
