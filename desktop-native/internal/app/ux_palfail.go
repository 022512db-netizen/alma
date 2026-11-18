package app

// ux_palfail: a conversation search that fails says so (after T3Code
// #38155). The palette read an error from /api/search/threads as an empty
// answer and showed "No results found.", so a server that was down or
// timing out looked like a search that matched nothing. The empty state
// now names the failure, and when commands or settings still match, a
// line under them says the conversations couldn't be searched.

import (
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// palFailNote is the line under a list whose conversation search failed.
func (a *App) palFailNote(c *ui.Context, p *theme.Palette) {
	if !a.pal.searchFailed || a.pal.searching {
		return
	}
	ui.Text(c.Key("palette-search-failed"), palT().searchFailed).FontSize(textXs).LineHeight(lhXs).
		TextColor(p.Destructive).Padding(6.5, 13)
}
