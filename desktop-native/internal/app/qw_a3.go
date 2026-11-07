package app

// qwQcFocusSoon is quick-chat-focus-input: each time the Quick Chat window
// is shown its textarea takes focus with the draft selected.
func (a *App) qwQcFocusSoon() {
	a.update(func() { a.qw.focus = true })
}

// qwQcTakeFocus reports, once, that the Quick Chat composer should focus.
func (a *App) qwQcTakeFocus() bool {
	if !a.qw.quick || !a.qw.focus {
		return false
	}
	a.qw.focus = false
	return true
}

// qwQcShow is the tray's "Quick Chat" (showQuickChatWindow): it always
// shows and focuses the window, never hides it as the shortcut's toggle
// does.
func (a *App) qwQcShow() {
	if a.qw.quick {
		a = a.qw.parent
	}
	if a == nil {
		return
	}
	if q := a.qw.qc; q != nil && q.win != nil && !q.win.IsDestroyed() && q.win.IsVisible() {
		q.win.Focus()
		q.app.qwQcFocusSoon()
		return
	}
	a.qwQcToggle()
}
