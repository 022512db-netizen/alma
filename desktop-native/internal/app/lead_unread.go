package app

import "strings"

// Lead child unread policy (Discord: jujuxia): completed Lead child sessions
// stay nested under their Lead parent and remain expandable/viewable, but by
// default they do not enter unread lists, unread dots, or reply notifications
// so the Lead main summary stays easy to find. Users can opt back in via
// Settings → Appearance → Sidebar → "Show Lead child chats in Unread"
// (ui.showLeadChildrenInUnread). Tool approvals and user questions always
// surface separately under Needs you and desktop/mobile alerts.

const leadUnreadPath = "ui.showLeadChildrenInUnread"

// showLeadChildrenInUnread reports whether settings.ui.showLeadChildrenInUnread
// is explicitly turned on (default false).
func (a *App) showLeadChildrenInUnread() bool {
	return truthy(a.settingAt(leadUnreadPath))
}

// isLeadChildThread reports whether thread id is an Alma child belonging to a
// Lead session, using persisted metadata.leadParentId and live leadHub links.
func (a *App) isLeadChildThread(id string) bool {
	if id == "" {
		return false
	}
	if t := a.threadByID(id); t != nil && sbLeadParentOf(t) != "" {
		return true
	}
	h := a.leadHub()
	if h == nil {
		return false
	}
	if a.leadNestParents(h)[id] != "" {
		return true
	}
	// Also cover Alma children spawned by non-Alma (e.g. Herdr) leads.
	target := "alma:" + id
	for ref, s := range h.all {
		if ref == target || strings.HasPrefix(ref, "alma:") {
			continue
		}
		for _, cr := range s.Children {
			if cr == target {
				return true
			}
		}
	}
	for ref, r := range h.refs {
		if ref == target || strings.HasPrefix(ref, "alma:") || r.links == nil {
			continue
		}
		for _, ch := range r.links.Children {
			if !ch.Archived && ch.Ref == target {
				return true
			}
		}
	}
	return false
}

// suppressLeadChildUnread reports whether id's unread state should be hidden:
// true only for completed Lead child threads when showLeadChildrenInUnread is
// off and the user did not manually mark it unread (and it is not a failed run).
func (a *App) suppressLeadChildUnread(id string) bool {
	if id == "" || a.showLeadChildrenInUnread() {
		return false
	}
	if st := w8States[a]; st != nil && (st.manualUnread[id] || st.failed[id]) {
		return false
	}
	return a.isLeadChildThread(id)
}

// threadUnread reports whether id should appear as unread in lists, dots, and
// badges.
func (a *App) threadUnread(id string) bool {
	return a.unread[id] && !a.suppressLeadChildUnread(id)
}

// hasAnyUnread reports whether any visible thread currently has an unread
// mark. One kept for a thread the list doesn't have (a room lane's, from
// before the server hid them) is nothing to read, as in hdsAlmaUnread.
func (a *App) hasAnyUnread() bool {
	for id, on := range a.unread {
		if on && (!a.threadsReady || a.threadByID(id) != nil) && !a.suppressLeadChildUnread(id) {
			return true
		}
	}
	return false
}

// pruneLeadChildUnread removes suppressed Lead child IDs from a.unread (which
// w8Unread then persists to alma.unreadThreadIds, cleaning up stale entries
// from earlier versions as well as live changes when the setting is off).
func (a *App) pruneLeadChildUnread() {
	if a.showLeadChildrenInUnread() || len(a.unread) == 0 {
		return
	}
	for id, on := range a.unread {
		if on && a.suppressLeadChildUnread(id) {
			delete(a.unread, id)
		}
	}
}
