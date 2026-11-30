package theme

import "github.com/egoist/mygo/ui"

// s1SelectionText is the selected text of a shadcn Input
// (selection:text-primary-foreground); its highlight stays index.css's
// unlayered ::selection, which outranks Tailwind's selection:bg-primary.
func s1SelectionText(p *Palette) ui.Color {
	if _, c, _ := r3Oklch(p.Primary); c < 0.06 || p.Sel.A != 0 {
		return p.Foreground // on r3Selection's mist-blue wash
	}
	return p.PrimaryForeground
}
