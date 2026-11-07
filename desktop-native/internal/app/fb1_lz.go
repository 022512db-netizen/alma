package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// fb1LzTheme gives the Live Coding editor's theme what CodeMirror draws
// of folds and snippets: .cm-foldPlaceholder in the comment color, with
// no background or border (codemirror-theme.ts), and
// @codemirror/autocomplete's base theme's .cm-snippetField (#00000022,
// #ffffff22 dark) and .cm-snippetFieldPosition (1.4px dotted #888).
func fb1LzTheme(t *editor.Theme, dark bool, comment ui.Color) {
	t.FoldPlaceholder = comment
	t.SnippetField = ui.Hex("#00000022")
	if dark {
		t.SnippetField = ui.Hex("#ffffff22")
	}
	t.SnippetFieldPosition = ui.Hex("#888")
}
