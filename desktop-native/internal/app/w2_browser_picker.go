package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// w2PickerState is the entry picker's Command state: the search text,
// the highlighted row and whether the input took focus yet.
type w2PickerState struct {
	search  string
	hi      int
	focused bool
	keyed   bool
}

// w2PickerFilter is cmdk's filter for the picker: every word of the
// query, case-insensitive, somewhere in the path.
func w2PickerFilter(files []string, q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return files
	}
	words := strings.Fields(q)
	var out []string
	for _, f := range files {
		lf := strings.ToLower(f)
		ok := true
		for _, w := range words {
			if !strings.Contains(lf, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, f)
		}
	}
	return out
}

// w2BrowserPicker is PreviewContainer's "Run dev server" entry picker,
// shown inline in the browser body: CommandInput (searchHtmlFiles),
// CommandEmpty (noHtmlFiles), the selectEntryFile group of HTML files
// with FileCode icons and a Check on the selected entry, and Cancel.
func (a *App) w2BrowserPicker(c *ui.Context, p *theme.Palette, s *artState) {
	st := &s.brw
	ps := &st.w2pick
	rows := w2PickerFilter(st.files, ps.search)
	if ps.hi >= len(rows) {
		ps.hi = len(rows) - 1
	}
	if ps.hi < 0 && len(rows) > 0 {
		ps.hi = 0
	}
	keyed := ps.keyed
	ps.keyed = false
	ui.Column(c.Key("w2-pick")).Grow(1).FillWidth().Padding(9.75).Gap(6.5).MinHeight(0).Children(func() {
		card := ui.Column(c.Key("w2-pick-card")).FillWidth().MaxWidth(208).Shrink(1).MinHeight(0).Radius(radiusMd).Clip().
			Background(p.Popover).Border(1, p.Border).
			Shadow(0, 4, 6, -1, ui.RGBA(0, 0, 0, 0.1)).Shadow(0, 2, 4, -2, ui.RGBA(0, 0, 0, 0.1))
		card.Children(func() {
			ui.Row(c.Key("search")).FillWidth().AlignItems(ui.Center).Padding(0, 9.75).Shrink(0).
				BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
				ui.Icon(c, w2ISearch).Size(13, 13).Shrink(0).Margin(0, 6.5, 0, 0).TextColor(p.Foreground).Opacity(0.5)
				ph := i18n.T("artifactsUi.searchHtmlFiles", "Search HTML files...")
				in := ui.TextInputBase(c.Key("q"), &ps.search).PlainSelection().Grow(1).Height(29.25).Padding(0).BorderWidth(0).
					Background(ui.Transparent).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).
					PlaceholderColor(p.MutedForeground).Placeholder(ph).Label(ph)
				if !ps.focused {
					in.Focus()
					ps.focused = true
				}
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyDown:
						if len(rows) > 0 {
							ps.hi = min(len(rows)-1, ps.hi+1)
							ps.keyed = true
						}
						return true
					case ui.KeyUp:
						if len(rows) > 0 {
							ps.hi = max(0, ps.hi-1)
							ps.keyed = true
						}
						return true
					case ui.KeyEnter:
						if ps.hi >= 0 && ps.hi < len(rows) {
							a.artBrowserStartEntry(s, rows[ps.hi])
						}
						return true
					case ui.KeyEscape:
						st.picking = false
						return true
					}
					return false
				})
			})
			if len(rows) == 0 {
				ui.Text(c.Key("empty"), i18n.T("artifactsUi.noHtmlFiles", "No HTML files found")).Padding(19.5, 9.75).FillWidth().
					FontSize(textSm).LineHeight(lhSm).TextAlign(ui.Center).TextColor(p.Foreground)
				return
			}
			ui.Scroll(c.Key("list")).FillWidth().MaxHeight(300).Shrink(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Padding(3.25).Children(func() {
					ui.Text(c, i18n.T("artifactsUi.selectEntryFile", "Select entry file")).FontSize(textXs).LineHeight(lhXs).FontWeight(500).
						TextColor(p.MutedForeground).Padding(4.875, 6.5)
					for i, f := range rows {
						it := ui.ButtonBase(c.Key("pick-"+f)).FillWidth().Padding(4.875, 6.5).Radius(radiusSm).Gap(6.5).
							AlignItems(ui.Center).Justify(ui.Start).Label(f)
						if it.Hovered() && ps.hi != i {
							ps.hi = i
						}
						if i == ps.hi {
							it.Background(p.Muted)
							if keyed {
								it.ScrollIntoView()
							}
						}
						it.Children(func() {
							ui.Icon(c, w2IFileCode).Size(13, 13).Shrink(0).TextColor(p.MutedForeground)
							ui.Text(c, f).FontSize(textSm).LineHeight(lhSm).TextColor(p.Foreground).SingleLine().Grow(1).Shrink(1).MinWidth(0).TextAlign(ui.Start)
							if f == st.entry {
								ui.Icon(c, w2ICheck).Size(13, 13).Shrink(0).TextColor(p.Foreground)
							}
						})
						if it.Clicked() {
							a.artBrowserStartEntry(s, f)
						}
					}
				})
			})
		})
		if a.artBrowserSmall(c.Key("pick-x"), p, artXIX, i18n.T("common.cancel", "Cancel")).Clicked() {
			st.picking = false
		}
	})
}
