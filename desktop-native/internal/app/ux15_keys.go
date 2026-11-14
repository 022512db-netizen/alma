package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// The keys T3Code's keybindings.ts gives and Alma had no answer for; the
// palette, model and effort keys are configurable (settings_keybindings.go):
//
//   - ⌘K opens the palette (commandPalette.toggle), the key every other
//     app gives it, beside Alma's ⌘F;
//   - ⌘⇧[ and ⌘⇧] step to the previous and next thread, as tabs do in a
//     browser (thread.previous / thread.next), beside Ctrl+Tab;
//   - ⌘⇧M opens the composer's model menu (modelPicker.toggle);
//   - ⌘⇧E steps the reasoning effort to the next level, the card showing
//     which (composer.effort);
//   - ⌘Z, with no text field focused, takes back the last delete while
//     its toast still offers Undo (thread.undo);
//   - in the composer, ⌥↑ with the caret at the start edits the last
//     queued message (thread.editQueuedMessage), and ⌘⇧↩ steers the first
//     into the running reply (thread.steerQueuedMessage).
func (a *App) ux15Shortcuts(c *ui.Context) {
	if a.palKey(c, "commandPalette") {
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
	if !a.pal.open && a.palKey(c, "modelPicker") {
		a.cmp.modelOpen = !a.cmp.modelOpen
		if a.cmp.modelOpen {
			a.cmp.modelQ, a.cmp.modelHi = "", 0
		}
	}
	if !a.pal.open && a.palKey(c, "reasoningEffort") {
		a.ux15StepEffort()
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

// ux15ShowFor is how long ⌘⇧E's card stays when the pointer isn't on it.
const ux15ShowFor = 1500 * time.Millisecond

// ux15StepEffort is ⌘⇧E: the next reasoning level of the open composer's
// model, after the highest Off, while nothing is being sent.
func (a *App) ux15StepEffort() {
	key := a.current
	m := a.cmpModel(a.pickModel())
	if !a.cmpSupportsReasoning(m) || (key != "" && a.generating[key]) || a.cmp.submitting {
		return
	}
	opts := append([]string{"off"}, cmpAllowedEfforts(m)...)
	i := slices.Index(opts, a.cmpEffort(key, m))
	a.cmpSetEffort(key, opts[(i+1)%len(opts)])
	h := &a.cmp.effortP
	h.open = true
	h.gen++
	g := h.gen
	time.AfterFunc(ux15ShowFor, func() {
		a.update(func() {
			if h.gen == g && !a.cmp.effortIn {
				h.open, h.want = false, false
			}
		})
	})
}

// ux15PaletteToggle is the commandPalette binding on the open palette,
// which holds the keys while it is up.
func (a *App) ux15PaletteToggle(root ui.Element) bool {
	v, ok := a.palBinding("commandPalette")
	if !ok {
		return false
	}
	mods, key, ok := kbSParse(v)
	return ok && root.OverlayShortcut(mods, key)
}
