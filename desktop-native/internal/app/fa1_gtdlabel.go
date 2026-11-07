package app

import "github.com/yetone/alma/desktop-native/internal/api"

// GTDSidebar's own label delete AlertDialog says sidebar.gtd.deleteLabel*
// ("Threads with this label will not be deleted."); the settings list says
// settings.ui.deleteLabel* ("…will no longer be tagged with it."). The dialog is the
// same one; it takes the sidebar's wording for the label the sidebar
// asked to delete.

var fa1GTDDel = map[*uiSLabels]*api.UISThreadLabel{}

func fa1GTDLabelDel(l *uiSLabels, lb *api.UISThreadLabel) { fa1GTDDel[l] = lb }

func fa1LabelDelKey(l *uiSLabels, key string) string {
	if l.del != nil && fa1GTDDel[l] == l.del {
		return "sidebar.gtd." + key
	}
	return "settings.ui." + key
}
