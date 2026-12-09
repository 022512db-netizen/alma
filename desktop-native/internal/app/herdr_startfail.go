package app

import (
	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// herdrHearStartFailures says, in a toast, that the agent a new tab or
// workspace was opened for didn't start, instead of leaving a bare shell
// where it was asked for (Discord: brodyliu68). iOS and Android show the
// same as an alert on the pane.
func (a *App) herdrHearStartFailures() {
	herdr.SetOnStartFailed(func(agent herdr.AgentKind, _ string, err error) {
		name := string(agent)
		for _, k := range herdr.AgentKinds {
			if k.Kind == agent {
				name = k.Title
			}
		}
		msg := err.Error()
		a.update(func() {
			a.pushToast(toastError, i18n.T("herdr.newTab.agentFailed", "{{agent}} didn't start", "agent", name), msg)
		})
	})
}
