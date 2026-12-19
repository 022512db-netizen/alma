package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsNewWorkspacesOnTuiPath is electron/herdr/send-skill.ts
// newWorkspacesOnTui: off (the default), a new workspace opens in Herdr
// Core whenever it runs; on, in the herdr TUI while it runs, and chats stop
// moving into Herdr Core by themselves. Each falls back to the other when
// it is down (Discord: xy).
const hdsNewWorkspacesOnTuiPath = "general.herdrNewWorkspacesOnTui"

// hdsNewWorkspacesRow renders "New workspaces open in" under Settings →
// General → Behavior.
func (a *App) hdsNewWorkspacesRow(c *ui.Context, p *theme.Palette) {
	s := &a.sw
	cur := "core"
	if s.get(hdsNewWorkspacesOnTuiPath) == true {
		cur = "tui"
	}
	opts := []selOpt{
		{"core", i18n.T("settings.general.herdrNewWorkspacesCore", "Herdr Core")},
		{"tui", i18n.T("settings.general.herdrNewWorkspacesTui", "herdr TUI")},
	}
	a2Mark(c, p, "settings-general-herdr-new-workspaces", sRowOf(c.Key("herdr-new-workspaces"), p, sRowSpec{
		title: i18n.T("settings.general.herdrNewWorkspaces", "New workspaces open in"),
		desc:  i18n.T("settings.generalShort.herdrNewWorkspaces", "When that one isn't running, the other is used"),
		reset: s.resetFor(hdsNewWorkspacesOnTuiPath),
		control: func() {
			if v, ok := s.rowSelect(c, p, "herdr-new-workspaces", cur, opts); ok {
				s.set(hdsNewWorkspacesOnTuiPath, v == "tui")
			}
		},
	}))
}
