package app

import (
	"context"
	"errors"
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

var ux23ISparkles = piSparkles

func (a *App) ux23RegenTitle(id string) {
	cl := a.client
	if cl == nil || id == "" {
		return
	}
	if ts := a.states[id]; ts != nil && ts.data != nil && len(ts.data.Messages) == 0 {
		a.showError(i18n.T("sidebar.regenerateTitleEmpty", "Nothing to name yet: the thread has no messages"))
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
		defer cancel()
		_, err := cl.RegenerateThreadTitle(ctx, id)
		if err == nil {
			return
		}
		msg := err.Error()
		var e *api.Error
		if errors.As(err, &e) && e.Message != "" {
			msg = e.Message
		}
		a.update(func() {
			a.showError(i18n.T("sidebar.regenerateTitleFailed", "Couldn't regenerate the title") + ": " + msg)
		})
	}()
}
