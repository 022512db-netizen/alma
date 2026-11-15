package app

// ux46. T3Code's thread menu shares a thread. Alma had the Share
// Conversation window (qw_share.go: pick messages, preview, Save as PNG,
// Copy) with no way in but an unbound palette hook. The thread menu's
// Share as image… now opens it for that thread, loading it first when it
// is not open.

import (
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

var luShare2 = lucide(`<path d="M12 2v13"></path><path d="m16 6-4-4-4 4"></path><path d="M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8"></path>`)

// ux46Share opens the share window for t once its messages are in.
func (a *App) ux46Share(t *api.Thread) {
	id := t.ID
	if a.current != id {
		a.navigate(id)
	}
	tries := 0
	var try func()
	try = func() {
		if ts := a.states[id]; ts != nil && ts.data != nil {
			a.qwShareOpen(id)
			return
		}
		if tries++; tries > 100 {
			return
		}
		time.AfterFunc(50*time.Millisecond, func() { a.update(try) })
	}
	try()
}
