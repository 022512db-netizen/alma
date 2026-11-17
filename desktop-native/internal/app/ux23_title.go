package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Regenerate Title (T3Code #33987): a thread named from its first message
// keeps that name while the conversation moves on. The thread menu, the
// palette and ⌘⌥R (regenerateTitle) name it again from its opening and its
// latest turns; the title thinks and types itself in as a first title
// does (m1_title.go), from the server's title_generating and
// title_generated.
//
// The glimmer (T3Code #29383): the row's title shimmers from the moment
// the regenerate is asked for, not only once the server has found its
// tool model and said title_generating, and it stops on every way out:
// the new title typing in, a refusal (with its toast), or a reply whose
// title_generated never reached this window.

var ux23ISparkles = piSparkles

// ux23SettleAfter is how long a successful reply waits for its
// title_generated before the glimmer stops on its own: the server
// broadcasts ahead of replying, so this only ends a glimmer whose event
// was lost with the socket.
var ux23SettleAfter = 2 * time.Second

func (a *App) ux23RegenTitle(id string) {
	cl := a.client
	if cl == nil || id == "" {
		return
	}
	if ts := a.states[id]; ts != nil && ts.data != nil && len(ts.data.Messages) == 0 {
		a.showError(i18n.T("sidebar.regenerateTitleEmpty", "Nothing to name yet: the thread has no messages"))
		return
	}
	m1TitleGenerating(id, true) // m1_title.go: the row glimmers at once
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
		defer cancel()
		_, err := cl.RegenerateThreadTitle(ctx, id)
		if err == nil {
			time.AfterFunc(ux23SettleAfter, func() { a.update(func() { ux23Settle(id) }) })
			return
		}
		msg := err.Error()
		busy := false
		var e *api.Error
		if errors.As(err, &e) {
			if e.Message != "" {
				msg = e.Message
			}
			// 409: a title is already being generated; that one's
			// title_generating owns the glimmer and ends it.
			busy = e.Status == http.StatusConflict
		}
		a.update(func() {
			if !busy {
				m1TitleGenerating(id, false)
			}
			a.showError(i18n.T("sidebar.regenerateTitleFailed", "Couldn't regenerate the title") + ": " + msg)
		})
	}()
}

// ux23Settle stops a glimmer the server's reply left running: still
// generating with no new title on its way means title_generated was lost.
func ux23Settle(id string) {
	if s := m1Titles[id]; s != nil && s.gen && !s.hasNew {
		m1TitleGenerating(id, false)
	}
}
