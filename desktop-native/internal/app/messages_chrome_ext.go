package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// msgOpenSnippet opens the selection toolbar's "Mention selection" dialog
// (the snippet dialog of the references pages) for text selected in
// message messageID of thread threadID. Left nil, the toolbar opens its own
// copy of that dialog (msgChromeSnippetDialog).
var msgOpenSnippet func(a *App, text, threadID, messageID string)

// msgChromeState is the message chrome's view state: the menu's detail
// popovers, the inline usage popover, the memory popover, the selection
// toolbar and the inline translations.
type msgChromeState struct {
	// The Usage / Context popover off the more menu.
	detailKind, detailMsg string
	detailHideAt          time.Time
	detailH               float32

	// The inline usage summary popover off an assistant message's footer.
	inlineUsage msgInlineUsageState

	// The memory popover off the Brain button.
	memMsg    string
	memHideAt time.Time
	memPres   map[string]*msgChromePres
	memH      float32

	sel   msgSelToolbar
	trans []*msgTranslation
	snip  msgSnippetDialog
}

// msgChromePres is a popover's mount through its exit animation.
type msgChromePres struct {
	was, leaving, entering bool
}

// shown is presence.shown: while open, and while it leaves after.
func (s *msgChromePres) shown(open bool) bool {
	switch {
	case open:
		s.leaving = false
	case s.was:
		s.leaving = true
	}
	s.entering = open && !s.was
	s.was = open
	return open || s.leaving
}

var msgChromeStates = map[*App]*msgChromeState{}

// msgChrome is a's chrome state; the UI goroutine alone reads it.
func (a *App) msgChrome() *msgChromeState {
	s := msgChromeStates[a]
	if s == nil {
		s = &msgChromeState{memPres: map[string]*msgChromePres{}}
		msgChromeStates[a] = s
	}
	return s
}

// msgMemoryButton is the hover toolbar's Brain button, shown when the
// message used, created or deleted memories; hovering it opens the memory
// popover.
func (a *App) msgMemoryButton(c *ui.Context, p *theme.Palette, m *api.Message, btn ghostIcon) {
	if !msgHasMemories(m) {
		return
	}
	a.msgMemoryButtonBuild(c, p, m, btn) // messages_chrome_memory.go
}

// msgMenuDetail hangs the Usage or Context popover off its menu row while
// the row or the popover is hovered.
func (a *App) msgMenuDetail(c *ui.Context, p *theme.Palette, m *api.Message, kind string, item ui.Element) {
	a.msgMenuDetailBuild(c, p, m, kind, item) // messages_chrome_usage.go
}

// msgSelectionOptions renders inline translations in place of the text
// they translate.
func (a *App) msgSelectionOptions(p *theme.Palette, s *msgUIState) {
	a.x1TxReplace(p, &s.prose, a.x1TxOwnerID) // x1_translate.go: in place, by message, formatting kept
}

// msgChromeOverlay draws the selection toolbar, its translating pill and
// its snippet dialog, once a frame above the composer.
func (a *App) msgChromeOverlay(c *ui.Context, p *theme.Palette, ts *threadState) {
	st := a.msgChrome()
	a.x1TxFrame() // x1_translate.go
	if a.msgMenu == "" {
		st.detailKind, st.detailMsg = "", ""
	} else {
		st.inlineUsage.clear()
	}
	if a.n3aS().menu != nil {
		st.inlineUsage.clear()
	}
	if st.inlineUsage.msgID != "" {
		if !a.msgShowTokenUsage() {
			st.inlineUsage.clear()
		} else if ts != nil {
			if st.inlineUsage.threadID == ts.id || st.inlineUsage.threadID == "" {
				if !st.inlineUsage.seen {
					st.inlineUsage.clear()
				} else {
					st.inlineUsage.seen = false
				}
			} else if cvSplitTreeOf(a.cvs.trees, a.current) == nil {
				st.inlineUsage.clear()
			}
		}
	}
	a.msgSelectionToolbar(c, p, ts) // messages_chrome_select.go
	a.msgChromeSnippetDialog(c, p)
}
