package theme

import "github.com/egoist/mygo/ui"

// s1SelectionText is the selected text of a shadcn Input
// (selection:text-primary-foreground); its highlight stays index.css's
// unlayered ::selection, which outranks Tailwind's selection:bg-primary.
func s1SelectionText(p *Palette) ui.Color { return p.PrimaryForeground }
