package app

import (
	"runtime"
	"time"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// In a browser (GOOS js) every mygo window is an element filling the
// page, so the notification card's own window covered the whole app: it
// is transparent, so the app showed through, but it took every click until
// the card went away (Discord: Chicring). There a notification is a toast
// in the window instead, with the card's click as its button.
var qwNtInWindow = func() bool { return runtime.GOOS == "js" }

// qwNtToast shows n as a toast: title, the subtitle and message (with the
// status, as the system's notifications show it), and a button running
// n's click. One that stays (Sticky, or Settings > General's "keep on
// screen") waits for its close button.
func (a *App) qwNtToast(n qwNtNotification) *toastItem {
	opts := hdnOptions(n, hdnSpec{}, "js")
	desc := opts.Body
	if opts.Subtitle != "" {
		desc = opts.Subtitle + " · " + desc
	}
	it := a.pushToast(toastPlain, opts.Title, desc)
	if n.OnClick != nil {
		it.action = n.CTA
		if it.action == "" {
			it.action = i18n.T("herdr.notify.open", "Open")
		}
		it.onAction = n.OnClick
	}
	switch {
	case n.Sticky || a.d1NotificationsStay():
		it.left = 24 * time.Hour
		it.c2Close = true
	case n.AutoDismiss > 0:
		it.left = n.AutoDismiss
	default:
		it.left = qwNtDefaultLife
	}
	return it
}
