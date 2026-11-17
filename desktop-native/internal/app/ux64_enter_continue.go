package app

import (
	"strings"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// Enter on an empty composer continues a turn that failed partway, as the
// error banner's Continue does (after T3Code #27079, where Enter on an
// empty prompt resumes an interrupted thread). The banner sat above the
// composer the caret was already in, and the only way on was the mouse
// or typing "continue" by hand. The placeholder says so while it holds.

// ux64CanEnterContinue reports whether an empty submit on key continues.
func (a *App) ux64CanEnterContinue(key, text string) bool {
	if key == "" || strings.TrimSpace(text) != "" || a.cmp.submitting || a.pickModel() == "" {
		return false
	}
	if len(a.cmp.atts[key]) > 0 || a.x1QuoteFor(key) {
		return false
	}
	ts := a.state(key)
	return ts.lastError != "" && a1CanContinue(ts, a.generating[key])
}

// ux64EnterContinue sends the Continue turn when an empty submit asks.
func (a *App) ux64EnterContinue(key, text string) bool {
	if !a.ux64CanEnterContinue(key, text) {
		return false
	}
	a.sendTo(key, i18n.T("chat.continueTurnMessage", "Continue"))
	return true
}

// ux64Placeholder is the composer's hint while Enter would continue.
func (a *App) ux64Placeholder(ph, key string) string {
	if !a.ux64CanEnterContinue(key, "") {
		return ph
	}
	return i18n.T("chat.enterToContinue", "Press Enter to continue, or type a message")
}
