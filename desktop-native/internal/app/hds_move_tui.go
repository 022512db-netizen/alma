package app

// Move to herdr TUI (Discord: xy): a Herdr Core chat moves back into the
// herdr TUI, its agent reopening the conversation there. The host's Alma
// does it (POST /api/herdr/move-to-tui) and says where it went on
// /ws/herdr ({"type":"moved"}), which the open chat and its pin follow.

import "github.com/yetone/alma/desktop-native/internal/i18n"

func (a *App) hdsMoveToTui(sel hdsSel, paneID string) {
	st := sel.Store
	if st == nil || paneID == "" {
		return
	}
	go func() {
		moved, skipped, err := st.MoveToTui(a.ctx, []string{paneID})
		if err != nil {
			a.hdsFail("herdr.moveToTui.failed", "Couldn't move it to the herdr TUI: {{error}}", err)
			return
		}
		a.update(func() {
			if moved > 0 {
				a.pushToast(toastSuccess, i18n.T("herdr.moveToTui.done", "Moved to the herdr TUI"), "")
				return
			}
			why := ""
			if len(skipped) > 0 {
				why = hdsMigrateWhy(skipped[0].Reason)
			}
			a.pushToast(toastError, i18n.T("herdr.moveToTui.stayed", "It stayed on Herdr Core: {{why}}", "why", why), "")
		})
	}()
}
