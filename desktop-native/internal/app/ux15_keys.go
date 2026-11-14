package app

import "github.com/egoist/mygo/ui"

// The keys T3Code's keybindings.ts gives and Alma had no answer for, kept
// beside the configurable ones (palette_keys.go):
//
//   - ⌘K opens the palette (commandPalette.toggle), the key every other
//     app gives it, beside Alma's ⌘F;
//   - ⌘⇧[ and ⌘⇧] step to the previous and next thread, as tabs do in a
//     browser (thread.previous / thread.next), beside Ctrl+Tab;
//   - ⌘⇧M opens the composer's model menu (modelPicker.toggle);
//   - ⌘Z, with no text field focused, takes back the last delete while
//     its toast still offers Undo (thread.undo);
//   - in the composer, ⌥↑ with the caret at the start edits the last
//     queued message (thread.editQueuedMessage), and ⌘⇧↩ steers the first
//     into the running reply (thread.steerQueuedMessage).
func (a *App) ux15Shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		if a.pal.open {
			a.closePalette()
		} else {
			a.openPalette()
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketLeft) {
		a.palStepThread(-1)
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyBracketRight) {
		a.palStepThread(1)
	}
	if !a.pal.open && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyM) {
		a.cmp.modelOpen = !a.cmp.modelOpen
		if a.cmp.modelOpen {
			a.cmp.modelQ, a.cmp.modelHi = "", 0
		}
	}
	// Only while there is a delete to take back and no text to undo in:
	// otherwise ⌘Z stays the Edit menu's.
	if g := a.ux15Undoable(); g != nil && !c.TextFocused() && c.Shortcut(ui.Cmd, ui.KeyZ) {
		a.ux7Undo(g)
		g.toast.removed = c.Now() // as its Undo button does
	}
}

// ux15Undoable is the newest delete whose toast still offers Undo.
func (a *App) ux15Undoable() *ux7Group {
	for i := len(a.ux7.groups) - 1; i >= 0; i-- {
		g := a.ux7.groups[i]
		if !g.done && g.toast != nil && g.toast.removed.IsZero() {
			return g
		}
	}
	return nil
}

// ux15QueueKey takes the composer's keys for the queued messages.
func (a *App) ux15QueueKey(key string, k ui.TextKey) bool {
	q := a.cmp.queue[key]
	if len(q) == 0 {
		return false
	}
	switch {
	case k.Key == ui.KeyUp && k.Mods == ui.Alt:
		if st, en := k.Selection(); st != 0 || en != 0 {
			return false
		}
		m := q[len(q)-1]
		a.cmp.editID, a.cmp.editText = m.id, m.content
	case k.Key == ui.KeyEnter && k.Mods == ui.Cmd|ui.Shift:
		if !a.generating[key] {
			return false
		}
		a.cmpSteer(key, q[0].id)
	default:
		return false
	}
	a.update(func() {})
	return true
}
