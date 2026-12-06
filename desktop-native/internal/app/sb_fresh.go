package app

// An untouched new chat goes when it is left (X: @LeptonBit). A project's
// + (sbNewThreadIn) makes the thread on the server at once, so the
// project's run defaults are seeded, and a chat left without a word stayed
// in the list as an empty "New Chat". The window's New Chat makes nothing
// until the first send; this one now ends the same way: leaving it with no
// messages, no unsent text or attachments, no reply or send in flight, its
// title and star untouched and no split group around it, deletes it
// quietly. Anything typed or sent keeps it, as any other chat.

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// sbMarkFresh notes a thread made empty for the user to start in.
func (a *App) sbMarkFresh(id string) {
	if a.sb.fresh == nil {
		a.sb.fresh = map[string]bool{}
	}
	a.sb.fresh[id] = true
}

// sbFreshEmpty reports whether id is still as it was made.
func (a *App) sbFreshEmpty(id string) bool {
	ts := a.states[id]
	if ts == nil || ts.data == nil || len(ts.data.Messages) > 0 || ts.fetching > 0 {
		return false
	}
	if a.generating[id] || a.sbHasDraft(id) || strings.TrimSpace(a.draft[id]) != "" {
		return false
	}
	if len(a.cmp.atts[id]) > 0 || len(a.cmp.queue[id]) > 0 || a.cmp.held[id] != "" {
		return false
	}
	t := a.threadByID(id)
	if t == nil || t.IsFavorited || t.Title != api.NewThreadTitle {
		return false
	}
	a.cvSplitLoad()
	return cvSplitTreeOf(a.cvs.trees, id) == nil
}

// sbLeaveFresh runs as the window goes from prev to next.
func (a *App) sbLeaveFresh(prev, next string) {
	if prev == "" || prev == next || !a.sb.fresh[prev] {
		return
	}
	if ts := a.states[prev]; ts != nil && ts.data != nil && len(ts.data.Messages) > 0 {
		delete(a.sb.fresh, prev) // used: an ordinary chat from now on
		return
	}
	if !a.sbFreshEmpty(prev) {
		return
	}
	delete(a.sb.fresh, prev)
	a.removeThread(prev)
	a.uxDraftForget(prev)
	a.sbTouch()
	c := a.client
	if c == nil {
		return
	}
	go func() { _ = c.DeleteThread(a.ctx, prev) }()
}
