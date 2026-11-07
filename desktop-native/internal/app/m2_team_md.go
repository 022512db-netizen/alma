package app

import "github.com/egoist/mygo/ui/markdown"

// m2TeamRemSpacing keeps the markdown theme's spacings at what they are at
// the chat's 13px when a view sets a smaller font: .alma-prose's margins,
// list padding and item padding are rems (13px), not ems, so the team
// channel's text-sm answers keep them (p→ul 9.75, li py 1.625, ul pl 6.5).
func m2TeamRemSpacing(t *markdown.Theme) {
	if t.FontSize <= 0 || t.FontSize == textBody {
		return
	}
	k := textBody / t.FontSize
	t.BlockSpacing *= k
	t.ItemSpacing *= k
	t.ListPadding *= k
	t.ListItemPadding *= k
	t.NestedListIndent *= k
	t.NestedListSpacing *= k
	t.CodeBlockPadding *= k
	t.RuleSpacing *= k // fb1
}
