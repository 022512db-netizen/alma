package app

import (
	"strings"
	"time"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// fa5PjHasProposal is ProjectCardDialog's proposal: the card's pending
// agent proposal, which keeps the consult pane on its "existing card" intro.
func fa5PjHasProposal(st *pjCardState) bool {
	return st.data != nil && st.data.Card != nil && st.data.Card.Proposal != nil
}

// fa5Upd is UpdaterDialog's onAutoUpdateStatus listener, which runs only
// while the dialog is open: an 'error' status seen then — a failed check as
// well as a failed download — becomes the dialog's downloadError, and a
// 'downloading' one clears it.
var fa5Upd struct {
	open   bool
	status string
	err    string
}

func fa5UpdaterErr(open bool, u *aboutUpdate) string {
	if open && !fa5Upd.open { // the listener subscribes: a status already there is no event
		fa5Upd.status = u.status
	}
	fa5Upd.open = open
	if u.status != fa5Upd.status {
		fa5Upd.status = u.status
		if open {
			switch u.status {
			case "error":
				fa5Upd.err = u.detail
				if fa5Upd.err == "" {
					fa5Upd.err = i18n.T("updater.downloadFailed", "Download failed. Please try again.")
				}
			case "downloading":
				fa5Upd.err = ""
			}
		}
	}
	return fa5Upd.err
}

// fa5PasteStamp is new Date().toISOString().replace(/[:.]/g, '-').
func fa5PasteStamp(t time.Time) string {
	return strings.Replace(t.UTC().Format("2006-01-02T15-04-05.000Z"), ".", "-", 1)
}
