package app

import "github.com/yetone/alma/desktop-native/internal/api"

// Wires the message area's optional hooks to the secondary windows:
// image clicks open the Lightbox window (gw_lightbox.go), as Electron's
// openImageInLightbox; the Strudel card's Play opens Live Coding with its
// code (gwlive_window.go); the sidebar counts each thread's waiting
// approvals and questions. msgOpenSnippet stays nil: the selection
// toolbar's text snippet dialog is msgChromeSnippetDialog, while
// pjOpenSnippetDialog snapshots whole turns.
func init() {
	msgOpenLightboxWindow = func(a *App, imgs []api.GwImage, index int, annotate bool) bool {
		if a.win == nil {
			return false // headless: the in-window lightbox
		}
		if annotate {
			a.gwOpenLightboxAnnotate(imgs, index)
		} else {
			a.gwOpenLightbox(imgs, index)
		}
		return true
	}
	msgLiveCodingOpen = func(a *App, code string, play bool) {
		a.gwlOpenLiveCoding(code)
	}
	// The sidebar's waiting badge: the pending approvals and questions of
	// the thread, from the same watcher the approval cards use
	// (usePendingToolApprovalsByThread / usePendingUserQuestionsByThread).
	sbWaitingCounts = func(a *App, threadID string) (approvals, questions int) {
		s := a.msgPending()
		for _, r := range s.approvals {
			if r.ThreadID == threadID {
				approvals++
			}
		}
		for _, q := range s.questions {
			if q.ThreadID == threadID {
				questions++
			}
		}
		return approvals, questions
	}
}
