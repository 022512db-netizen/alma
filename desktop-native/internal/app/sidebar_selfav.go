package app

// Select Mode favorites the picked threads together, beside Delete: before,
// a batch could only be deleted, and starring ten threads took ten context
// menus (Discord: Lifesign). When every picked thread is a favorite already
// the button takes them all out instead.

import (
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"

	"github.com/egoist/mygo/ui"
)

// sbAllFavorited reports whether every thread in ids is a favorite.
func (a *App) sbAllFavorited(ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if t := a.threadByID(id); t != nil && !t.IsFavorited {
			return false
		}
	}
	return true
}

// sbFavoriteSelected stars every thread in ids, or, when all of them are
// starred, unstars them all (which also takes them off the project card).
func (a *App) sbFavoriteSelected(ids []string) {
	all := a.sbAllFavorited(ids)
	for _, id := range ids {
		if t := a.threadByID(id); t != nil && t.IsFavorited == all {
			a.sbToggleFavorite(id)
		}
	}
}

func sbSelFavLabel(allFavorited bool) string {
	if allFavorited {
		return i18n.T("sidebar.selectionMode.unfavorite", "Unfavorite")
	}
	return i18n.T("sidebar.selectionMode.favorite", "Favorite")
}

// sbSelFavButton is the select bar's Favorite, a ghost button the size of
// its Delete.
func (a *App) sbSelFavButton(c *ui.Context, p *theme.Palette, h, padX, radius, icon, fs, lh float32) {
	ids := a.sbSelectedIDs()
	n := len(ids)
	all := a.sbAllFavorited(ids)
	label := sbSelFavLabel(all)
	b := ui.ButtonBase(c.Key("sbSelFav")).Height(h).PaddingX(padX).Radius(radius).AlignItems(ui.Center).Label(label).Disabled(n == 0)
	if b.Hovered() && n > 0 {
		b.Background(p.Muted)
	}
	b.Children(func() {
		ui.Icon(c, luStar).Size(icon, icon).TextColor(p.Foreground).MarginEnd(3.25)
		ui.Text(c, label).FontSize(fs).LineHeight(lh).FontWeight(500).TextColor(p.Foreground)
	})
	if b.Clicked() && n > 0 {
		a.sbFavoriteSelected(ids)
	}
}
