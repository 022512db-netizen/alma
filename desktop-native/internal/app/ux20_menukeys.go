package app

import "github.com/egoist/mygo/ui"

// The sidebar thread menu from the keyboard, as a native context menu is
// and T3Code's Radix ones are: the menu key or Shift+F10 on a row (F6
// reaches the rows) opens it below the row, its first item focused; ↑↓,
// Home and End move among the items, → or Enter opens a submenu at its
// first item and ← goes back; Escape, or an item chosen, puts the focus
// back on the row. A menu the pointer opened takes ↓ (↑) to its first
// (last) item.

const ux20First = "\x00first"

// ux20RowMenuKey opens row id's menu from the keyboard.
func (a *App) ux20RowMenuKey(row ui.Element, id string) {
	if !row.Shortcut(0, ui.KeyContextMenu) && !row.Shortcut(ui.Shift, ui.KeyF10) {
		return
	}
	b := row.Bounds()
	a.sbOpenMenu(id, b.X+12, b.Y+b.H)
	if m := a.sb.menu; m != nil {
		m.key = true
		a.sb.menuFocus = ux20First
	}
}

// ux20MenuItemFocus focuses item b when the keyboard asked for it; first
// is the menu's own: whether b is its first item.
func (a *App) ux20MenuItemFocus(b ui.Element, key string, first *bool) {
	s := &a.sb
	if want := s.menuFocus; want != "" && (want == key || want == ux20First && *first) {
		s.menuFocus = ""
		b.FocusFromKeyboard()
	}
	*first = false
}

// ux20SubKeys opens submenu key from the keyboard: → or Enter.
func (a *App) ux20SubKeys(b ui.Element, key string, open bool) {
	if !open {
		return
	}
	if b.Shortcut(0, ui.KeyRight) || b.Clicked() && b.FocusVisible() {
		a.sb.subOpen, a.sb.subFocus = key, true
	}
}

// ux20SubFirst returns the submenu's item hook: the first item takes the
// focus when the keyboard opened it.
func (a *App) ux20SubFirst() func(ui.Element) ui.Element {
	first := true
	return func(b ui.Element) ui.Element {
		if first && a.sb.subFocus {
			a.sb.subFocus = false
			b.FocusFromKeyboard()
		}
		first = false
		return b
	}
}

// ux20SubBack is ← in a submenu: it closes, its item focused again.
func (a *App) ux20SubBack(sp ui.Element) {
	if sp.Shortcut(0, ui.KeyLeft) {
		a.sb.menuFocus, a.sb.subOpen = a.sb.subOpen, ""
	}
}

// ux20MenuArrows is ↓ or ↑ in a menu the pointer opened, nothing in it
// focused yet.
func (a *App) ux20MenuArrows(panel, sub ui.Element, open bool) {
	if !open || panel.FocusWithin() || sub != (ui.Element{}) && sub.FocusWithin() {
		return
	}
	switch {
	case panel.OverlayShortcut(0, ui.KeyDown):
		a.sb.menuFocus = ux20First
	case panel.OverlayShortcut(0, ui.KeyUp):
		a.sb.menuFocus = "del"
	}
}

// ux20MenuClosed puts the focus back on the row a keyboard menu opened
// from.
func (a *App) ux20MenuClosed() {
	if m := a.sb.menu; m != nil && m.key {
		a.f6.sideReq = m.threadID
	}
	a.sb.menuFocus, a.sb.subFocus = "", false
}

// ux20RevealCurrent scrolls the thread list to the open thread when it
// changes, however it was opened — search, the palette, ⌘⇧] — as little
// as shows its row, as T3Code's sidebar follows a picked search result.
// It runs once the frame's rows are known (sb.simpleItems, sb.mo.shown).
func (a *App) ux20RevealCurrent() {
	if a.current == "" || a.current == a.sb.revealed {
		return
	}
	if at := a.sbSimpleAt(a.current); at >= 0 {
		a.sb.revealed = a.current
		a.threadList.ScrollIntoView(at)
	}
}

// sbSimpleAt is where the Simple list draws the thread's row, -1 when it
// doesn't. The list's rows aren't the threads': a folded group hides its
// members and adds a header, a lead's agents and herdr sessions have rows
// of their own. Counting threads instead scrolled the list to some other
// row on every click (Discord: ɴᴇᴋᴏ).
func (a *App) sbSimpleAt(id string) int {
	s := &a.sb
	if len(s.simpleItems) > 0 {
		for i := range s.simpleItems {
			it := &s.simpleItems[i]
			if it.isGroup || it.lgKind != lgFlatThread {
				continue
			}
			if t := a.sbThread(it.rowIdx); t != nil && t.ID == id {
				return i + s.simpleLead
			}
		}
		return -1
	}
	for i, ti := range s.mo.shown {
		if t := a.sbThread(ti); t != nil && t.ID == id {
			return i + s.simpleLead
		}
	}
	return -1
}
