package app

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// ⌘1–⌘9 (Ctrl elsewhere) open the sidebar's first nine visible threads, as
// T3Code's: holding the modifier alone shows each row's number in place of
// its status, so the jump can be read before it is made.

type ux3State struct {
	order, next []string // the thread rows drawn last frame, and this frame
}

// ux3Begin starts a sidebar frame's row list.
func (a *App) ux3Begin() {
	a.ux3.order, a.ux3.next = a.ux3.next, a.ux3.order[:0]
}

// ux3Row records a drawn row; it returns the row's number (1–9), or 0.
func (a *App) ux3Row(id string) int {
	a.ux3.next = append(a.ux3.next, id)
	if n := len(a.ux3.next); n <= 9 {
		return n
	}
	return 0
}

// ux3Held: only the primary modifier is down, the badges show.
func ux3Held(c *ui.Context) bool { return c.Modifiers() == ui.Cmd }

// ux3Shortcuts opens the nth thread on ⌘n.
func (a *App) ux3Shortcuts(c *ui.Context) {
	for i := 0; i < 9; i++ {
		if c.Shortcut(ui.Cmd, ui.Key1+ui.Key(i)) && i < len(a.ux3.order) && a.ux3.order[i] != a.current {
			a.navigate(a.ux3.order[i])
		}
	}
}

// ux3Badge is a row's ⌘n.
func ux3Badge(c *ui.Context, p *theme.Palette, n int) {
	ui.Text(c, ux3Label(n)).Shrink(0).FontSize(10.5).LineHeight(1.4).FontFeatures("tnum").
		Padding(0, 4.875).MarginEnd(3.25).Radius(4.875).Border(1, p.Border.Alpha(.6)).TextColor(p.MutedForeground)
}

// ux3Label is ⌘n on macOS, Ctrl+n elsewhere.
func ux3Label(n int) string { return ux3Mod() + itoa(n) }

// ux3Mod is the primary modifier as a key cap reads it: ⌘ on macOS,
// Ctrl+ elsewhere, where ui.Cmd is Ctrl.
func ux3Mod() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}
