package app

// A project's chats in the order they were dragged to (Discord:
// zyd147_79408). A chat row dragged over another row of the same project
// takes its place, as a project header does among the projects (w8_dnd.go);
// on release the order is saved for that project in
// settings.ui.projectThreadOrder ({projectId: [threadId, …]}), so each
// project keeps its own. A chat the saved order doesn't know (a new one)
// leads the project, newest first, until the list is dragged again. The
// drag is still the row's reference drag: dropped on a pane's edge it
// still opens a split, on a composer an @ mention.

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	z9OrderKey   = "projectThreadOrder"
	z9SortKey    = "projectThreadSort"
	z9SortRecent = "recent"
	z9SortManual = "manual"
)

// z9NormalizeSort maps any unknown or empty value to "recent".
func z9NormalizeSort(v string) string {
	if v == z9SortManual {
		return z9SortManual
	}
	return z9SortRecent
}

// z9SortMode is the project chat sort mode ("recent" by default, or "manual").
func (a *App) z9SortMode() string {
	v, _ := a.sbUI()[z9SortKey].(string)
	return z9NormalizeSort(v)
}

// z9SetSortMode switches between recent-activity and manual ordering, keeping
// any saved projectThreadOrder intact so toggling back preserves it.
func (a *App) z9SetSortMode(mode string) {
	mode = z9NormalizeSort(mode)
	if mode != z9SortManual {
		if st := z9States[a]; st != nil && st.dragged != "" {
			*st = z9State{}
		}
	}
	a.sbSaveUI(map[string]any{z9SortKey: mode})
	a.sb.settingsVer++
	a.sb.proj.rev++
}

// z9SortMenu adds the Recent activity / Manual order switcher to a project
// header's context menu.
func (a *App) z9SortMenu(c *ui.Context, p *theme.Palette, open bool) {
	cur := a.z9SortMode()
	ui.Text(c, i18n.T("sidebar.project.sort", "Sort chats")).Padding(4.875, 6.5).FontSize(textXs).LineHeight(lhXs).FontWeight(500).TextColor(p.MutedForeground)
	item := func(key string, icon *ui.SVG, label, mode string) {
		var tr func()
		if cur == mode {
			tr = func() { ui.Icon(c, luCheck).Size(13, 13).TextColor(p.Foreground).Shrink(0).MarginStart(6.5) }
		}
		if sbMenuItem(c, p, key, icon, p.MutedForeground, label, p.Foreground, tr).Clicked() && open {
			if cur != mode {
				a.z9SetSortMode(mode)
			}
			a.sb.wsMenu = nil
		}
	}
	item("s-recent", sbIClock, i18n.T("settings.ui.projectThreadSortRecent", "Recent activity"), z9SortRecent)
	item("s-manual", luGripVertical, i18n.T("settings.ui.projectThreadSortManual", "Manual order"), z9SortManual)
}
type z9State struct {
	dragged, group string   // the chat dragged, its project
	initial, local []string // the project's chats at drag start, and now
	over           string   // the row last swapped with (w8ProjDrag's projOver)
	sawOver        bool
}

var z9States = map[*App]*z9State{}

func (a *App) z9() *z9State {
	st := z9States[a]
	if st == nil {
		st = &z9State{}
		z9States[a] = st
	}
	return st
}

// z9Order is the project's chat order: the live one while one of its chats
// drags, else the saved one (nil when it has none).
func (a *App) z9Order(gid string) []string {
	if st := z9States[a]; st != nil && st.dragged != "" && st.group == gid {
		return st.local
	}
	m, _ := a.sbUI()[z9OrderKey].(map[string]any)
	l, _ := m[gid].([]any)
	if len(l) == 0 {
		return nil
	}
	out := make([]string, 0, len(l))
	for _, v := range l {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// z9Apply puts th (indexes into the threads, already in the project's usual
// order) in the project's chat order; the chats it doesn't know lead, in
// their usual order.
func (a *App) z9Apply(gid string, th []int) {
	if a.z9SortMode() != z9SortManual {
		return
	}
	order := a.z9Order(gid)
	if len(order) == 0 || len(th) < 2 {
		return
	}
	rank := make(map[string]int, len(order))
	for i, id := range order {
		if _, dup := rank[id]; !dup {
			rank[id] = i
		}
	}
	var fresh, known []int
	for _, ti := range th {
		if _, ok := rank[a.sbThread(ti).ID]; ok {
			known = append(known, ti)
		} else {
			fresh = append(fresh, ti)
		}
	}
	// known is short (one project's chats): an insertion sort keeps it stable
	for i := 1; i < len(known); i++ {
		for j := i; j > 0 && rank[a.sbThread(known[j]).ID] < rank[a.sbThread(known[j-1]).ID]; j-- {
			known[j], known[j-1] = known[j-1], known[j]
		}
	}
	copy(th, fresh)
	copy(th[len(fresh):], known)
}

// z9RowDrag makes a project's chat row a reorder source and target. Called
// after w8ThreadDrag has made it draggable.
func (a *App) z9RowDrag(row ui.Element, gi int, id string) {
	if a.z9SortMode() != z9SortManual || a.sb.mo.x.drawing || gi < 0 || gi >= len(a.sb.proj.groups) {
		return
	}
	g := &a.sb.proj.groups[gi]
	if g.ws == nil { // Uncategorized stays newest first
		return
	}
	st := a.z9()
	if row.Dragging() && st.dragged == "" {
		ids := make([]string, 0, len(g.threads))
		for _, ti := range g.threads {
			ids = append(ids, a.sbThread(ti).ID)
		}
		st.dragged, st.group = id, g.id
		st.initial = ids
		st.local = append([]string(nil), ids...)
	}
	z5ProjDragOpacity(row, st.dragged == id) // z5_projdrag.go: the dragged one at .4
	if st.dragged == "" || st.group != g.id {
		return
	}
	if _, ok := ui.Drop[cvSplitDrag](row); ok {
		a.z9Finalize()
		return
	}
	d, ok := ui.DragOver[cvSplitDrag](row)
	if !ok || d.ThreadID != st.dragged || d.ThreadID == id {
		return
	}
	st.sawOver = true
	if st.over == id {
		return
	}
	st.over = id
	from, to := w8Index(st.local, d.ThreadID), w8Index(st.local, id)
	if from < 0 || to < 0 || from == to {
		return
	}
	next := append([]string(nil), st.local...)
	moved := next[from]
	next = append(next[:from], next[from+1:]...)
	next = append(next[:to], append([]string{moved}, next[to:]...)...)
	st.local = next
	a.sb.proj.rev++
}

// z9DragTick ends a reorder whose drag ended off the project's rows (on a
// pane, a composer, nowhere) or that Escape gave up: the order it reached is
// kept, as a project header's is.
func (a *App) z9DragTick(c *ui.Context) {
	st := z9States[a]
	if st == nil || st.dragged == "" {
		return
	}
	if _, ok := ui.DraggedValue[cvSplitDrag](c); !ok {
		a.z9Finalize()
		return
	}
	if !st.sawOver {
		st.over = ""
	}
	st.sawOver = false
}

// z9Finalize saves the project's order when the drag changed it.
func (a *App) z9Finalize() {
	st := a.z9()
	if st.dragged == "" {
		return
	}
	gid, next := st.group, st.local
	changed := strings.Join(st.initial, "|") != strings.Join(next, "|")
	*st = z9State{}
	a.sb.proj.rev++
	if !changed {
		return
	}
	all := map[string]any{}
	if cur, ok := a.sbUI()[z9OrderKey].(map[string]any); ok {
		for k, v := range cur {
			all[k] = v
		}
	}
	l := make([]any, len(next))
	for i, id := range next {
		l[i] = id
	}
	all[gid] = l
	a.sbSaveUI(map[string]any{z9OrderKey: all})
}
