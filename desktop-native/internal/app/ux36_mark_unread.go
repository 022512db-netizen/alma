package app

// T3Code's Mark unread (threadActionMenu, and "Mark unread (n)" for a
// selection): a thread read too early, or one to come back to, gets its
// unread dot back. Alma only ever cleared the dot. Now a thread's menu
// has Mark as Unread (Mark as Read on one that carries the dot), the
// selection's menu does it for every selected thread, and the palette
// marks the open thread.
//
// The open thread marked unread keeps its dot while it stays open: the
// window getting the focus back (w8Unread's markRead) leaves it alone
// until another thread is opened.

import "github.com/yetone/alma/desktop-native/internal/i18n"

var luMailDot = lucide(`<path d="M22 13V6a2 2 0 0 0-2-2H4a2 2 0 0 0-2 2v12c0 1.1.9 2 2 2h9"></path><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"></path><circle cx="19" cy="19" r="3"></circle>`)

// ux36Held is the open thread marked unread by hand.
var ux36Held string

func init() {
	palHooks["action:mark-unread"] = func(a *App) { a.ux36SetUnread([]string{a.current}, true) }
	paletteActions = append(paletteActions,
		paletteActionItem{id: "action:mark-unread", labelKey: "sidebar.contextMenu.markUnread", label: "Mark as Unread",
			keywords: []string{"unread", "mark", "later", "dot", "read"}, icon: luMailDot, needsThread: true})
}

// ux36SetUnread marks ids unread (on) or read.
func (a *App) ux36SetUnread(ids []string, on bool) {
	if a.qwQuickChat() {
		return
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if on {
			a.unread[id] = true
			st := a.w8()
			if st.manualUnread == nil {
				st.manualUnread = map[string]bool{}
			}
			st.manualUnread[id] = true
			if id == a.current {
				ux36Held = id
			}
		} else {
			a.rsRead(id) // rs_readsync.go
			delete(a.w8().manualUnread, id)
			if id == ux36Held {
				ux36Held = ""
			}
		}
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

// ux36AllUnread reports whether every one of ids carries the dot.
func (a *App) ux36AllUnread(ids []string) bool {
	for _, id := range ids {
		if !a.threadUnread(id) {
			return false
		}
	}
	return len(ids) > 0
}

// ux36Label is the menu item for ids: Mark as Read when all are unread.
func ux36Label(allUnread bool, n int) string {
	if allUnread {
		if n > 1 {
			return i18n.T("sidebar.contextMenu.markReadN", "Mark as Read ({{count}})", "count", n)
		}
		return i18n.T("sidebar.contextMenu.markRead", "Mark as Read")
	}
	if n > 1 {
		return i18n.T("sidebar.contextMenu.markUnreadN", "Mark as Unread ({{count}})", "count", n)
	}
	return i18n.T("sidebar.contextMenu.markUnread", "Mark as Unread")
}
