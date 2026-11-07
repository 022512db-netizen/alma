package ui

import "github.com/egoist/mygo/internal/platform"

// LinkMenu, when set, gives the context menu that opens on a link items
// of its own, before the menu's other ones and a separator: the editing
// menu of the selectable text the link is in, the ContextMenu of an
// element around it, or a menu of only these where neither is. Given the
// link's destination (Link's url, or LinkTarget's), it returns the items;
// an empty Label is a separator. Run runs as the item is chosen.
var LinkMenu func(url string) []LinkMenuItem

// LinkMenuItem is an item LinkMenu returns.
type LinkMenuItem struct {
	Label string
	Run   func()
}

// LinkTarget sets the destination LinkMenu is given for a link whose
// clicks the view handles itself (a Link with an empty url).
func (_handle Element) LinkTarget(url string) Element {
	_node := _handle.node()
	if _node == nil {
		return Element{}
	}
	_node.linkURL = url
	return _handle
}

// linkAt returns the innermost link in chain, or nil.
func (rt *engine) linkAt(chain []uint64) *state {
	if LinkMenu == nil {
		return nil
	}
	for _, id := range chain {
		if s := rt.states[id]; s != nil && s.linkURL != "" && s.flags&flagDisabled == 0 {
			return s
		}
	}
	return nil
}

// linkURLOf returns the destination of link l, or "" for none.
func linkURLOf(l *state) string {
	if l == nil {
		return ""
	}
	return l.linkURL
}

// linkMenu opens a menu of LinkMenu's items alone, for a link that is in
// no text or element with a menu.
func (rt *engine) linkMenu(s *state) {
	rt.openMenu(s.id, false, &platform.Menu{}, nil, nil)
}

// prependLink puts LinkMenu's items for the link the menu opens on before
// the items of p, which keep their places for the menu's own function
// (offset).
func (rt *engine) prependLink(p *shownMenu, link string) {
	if link == "" || LinkMenu == nil {
		return
	}
	items := LinkMenu(link)
	for len(items) > 0 && items[len(items)-1].Label == "" {
		items = items[:len(items)-1]
	}
	if len(items) == 0 {
		return
	}
	if len(p.menu.Items) > 0 {
		items = append(items, LinkMenuItem{})
	}
	k := len(items)
	shiftMenuIDs(p.menu, k)
	head := make([]*platform.MenuItem, 0, k+len(p.menu.Items))
	labels := make([]string, 0, k+len(p.labels))
	actions := make([]func(), k, k+len(p.labels))
	for i, it := range items {
		mi := &platform.MenuItem{ID: i + 1, Label: it.Label, Enabled: true, Visible: true}
		if it.Label == "" {
			mi.Type, mi.Enabled = platform.MenuItemSeparator, false
		}
		head = append(head, mi)
		labels = append(labels, it.Label)
		actions[i] = it.Run
	}
	p.menu.Items = append(head, p.menu.Items...)
	p.labels = append(labels, p.labels...)
	p.actions = append(actions, make([]func(), len(p.labels)-k)...)
	if p.commands != nil {
		p.commands = append(make([]string, k), p.commands...)
	}
	p.offset = k
}

// shiftMenuIDs adds k to the ID of every item of m and of its submenus.
func shiftMenuIDs(m *platform.Menu, k int) {
	for _, it := range m.Items {
		if it.ID > 0 {
			it.ID += k
		}
		if it.Submenu != nil {
			shiftMenuIDs(it.Submenu, k)
		}
	}
}
