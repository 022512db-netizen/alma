package app

// The browser's recent pages (Discord: EC): the address bar lists the pages
// visited last as it is focused, and the ones matching what is typed as the
// user types, as a browser's address bar does, so an address visited once
// never has to be typed out again. ↑/↓ pick one, Enter opens it, Esc closes
// the list, ⇧⌫ or the row's × forgets it.
//
// Pages the user opened, on this computer, kept in the local prefs: an
// agent's tabs are left out, as they are not where the user went.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

const (
	bpHistoryPref = "browser.history"
	bpHistoryMax  = 300 // pages kept
	bpHistoryShow = 8   // rows the list shows
)

// bpVisit is one page in the history.
type bpVisit struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	At    int64  `json:"at"` // unix ms of the last visit
}

type bpHistoryState struct {
	loaded bool
	list   []bpVisit // newest first

	open   bool   // the list is showing
	query  string // the text it was built for
	sel    int    // the row ↑/↓ chose, -1 none
	hover  bool   // the pointer was on the list last frame
	rows   []bpVisit
	forTab string
	pick   string // a row Enter chose, for the next frame to open
}

var bpHist bpHistoryState

func (h *bpHistoryState) load() {
	if h.loaded {
		return
	}
	h.loaded = true
	var list []bpVisit
	if artPrefGet(bpHistoryPref, &list) {
		h.list = list
	}
}

func (h *bpHistoryState) save() { artPrefSet(bpHistoryPref, h.list) }

// bpHistoryURLOK: only web pages go in the history.
func bpHistoryURLOK(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// note records a visit to u (moving it to the front) or, when u is the
// newest already, its title.
func (h *bpHistoryState) note(u, title string, now time.Time) {
	if !bpHistoryURLOK(u) {
		return
	}
	h.load()
	if len(h.list) > 0 && h.list[0].URL == u {
		if title == "" || h.list[0].Title == title {
			return
		}
		h.list[0].Title = title
		h.save()
		return
	}
	v := bpVisit{URL: u, Title: title, At: now.UnixMilli()}
	for i, e := range h.list {
		if e.URL == u {
			if v.Title == "" {
				v.Title = e.Title
			}
			h.list = append(h.list[:i], h.list[i+1:]...)
			break
		}
	}
	h.list = append([]bpVisit{v}, h.list...)
	if len(h.list) > bpHistoryMax {
		h.list = h.list[:bpHistoryMax]
	}
	h.save()
}

// title sets the title of u's newest visit.
func (h *bpHistoryState) title(u, title string) {
	if title == "" || !bpHistoryURLOK(u) {
		return
	}
	h.load()
	for i := range h.list {
		if h.list[i].URL == u {
			if h.list[i].Title != title {
				h.list[i].Title = title
				h.save()
			}
			return
		}
	}
}

func (h *bpHistoryState) forget(u string) {
	h.load()
	for i, e := range h.list {
		if e.URL == u {
			h.list = append(h.list[:i], h.list[i+1:]...)
			h.save()
			break
		}
	}
	for i, e := range h.rows {
		if e.URL == u {
			h.rows = append(h.rows[:i], h.rows[i+1:]...)
			break
		}
	}
	if h.sel >= len(h.rows) {
		h.sel = len(h.rows) - 1
	}
}

// bpBareURL is an address as it is typed: no scheme, no www., no trailing /.
func bpBareURL(u string) string {
	s := strings.ToLower(u)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	s = strings.TrimPrefix(s, "www.")
	return strings.TrimSuffix(s, "/")
}

// bpHistoryMatch is the pages the list shows for q: the newest when q is
// empty or the address shown (current, left out), else the pages whose
// address starts with q first, then those whose address or title has it.
func bpHistoryMatch(list []bpVisit, q, current string) []bpVisit {
	q = strings.TrimSpace(q)
	var out []bpVisit
	if q == "" || q == current {
		for _, v := range list {
			if v.URL != current {
				out = append(out, v)
				if len(out) == bpHistoryShow {
					break
				}
			}
		}
		return out
	}
	bq := bpBareURL(q)
	lq := strings.ToLower(q)
	var later []bpVisit
	for _, v := range list {
		bu := bpBareURL(v.URL)
		switch {
		case strings.HasPrefix(bu, bq) || strings.HasPrefix(strings.ToLower(v.URL), lq):
			if bu == bq {
				continue // what is typed already
			}
			out = append(out, v)
		case strings.Contains(bu, bq) || strings.Contains(strings.ToLower(v.Title), lq):
			later = append(later, v)
		}
		if len(out) >= bpHistoryShow {
			break
		}
	}
	out = append(out, later...)
	if len(out) > bpHistoryShow {
		out = out[:bpHistoryShow]
	}
	return out
}

// bpHistoryTrack is the address bar's per-frame bookkeeping: it opens the
// list as the bar takes the focus or its text changes, and closes it once
// the focus has left it (unless the pointer is on the list, mid-click).
func (a *App) bpHistoryTrack(tabID, text, current string, focused, gained bool) {
	h := &bpHist
	h.load()
	if !focused {
		if !h.hover {
			h.open = false
		}
		return
	}
	if gained || h.forTab != tabID {
		h.open, h.forTab, h.query, h.sel = true, tabID, "\x00", -1
	}
	if text != h.query {
		if !gained && h.query != "\x00" {
			h.open = true
		}
		h.query = text
		h.rows = bpHistoryMatch(h.list, text, current)
		h.sel = -1
	}
}

// bpHistoryKey is the address bar's key handler while the list shows; the
// URL to open on Enter when a row was chosen.
func (a *App) bpHistoryKey(k ui.TextKey) (handled bool, open string) {
	h := &bpHist
	if !h.open || len(h.rows) == 0 {
		return false, ""
	}
	n := len(h.rows)
	switch {
	case k.Key == ui.KeyDown && k.Mods == 0:
		h.sel = (h.sel+2)%(n+1) - 1 // -1 (none) → 0 … n-1 → -1
		return true, ""
	case k.Key == ui.KeyUp && k.Mods == 0:
		h.sel = (h.sel+n+1)%(n+1) - 1 // -1 → n-1 … 0 → -1
		return true, ""
	case k.Key == ui.KeyEscape:
		h.open = false
		return true, ""
	case (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) && k.Mods == ui.Shift && h.sel >= 0:
		h.forget(h.rows[h.sel].URL)
		return true, ""
	case k.Key == ui.KeyEnter && h.sel >= 0 && h.sel < n:
		u := h.rows[h.sel].URL
		h.open = false
		return true, u
	}
	return false, ""
}

// bpHistoryList draws the list under the address bar's box; the URL of a
// row clicked.
func (a *App) bpHistoryList(c *ui.Context, p *theme.Palette, box ui.Element) string {
	h := &bpHist
	if !h.open || len(h.rows) == 0 {
		h.hover = false
		return ""
	}
	picked := ""
	width := box.Bounds().W
	if width < 260 {
		width = 260
	}
	// &h.open: an outside press or Esc closes it between frames.
	panel := ui.PopoverBase(c, box, &h.open, func(panel ui.Element) {
		panel.AttachTo(box, ui.AnchorBottomStart, ui.AnchorTopStart).Margin(4, 0, 0, 0)
		panel.Width(width).Padding(3.25).Radius(radiusMd).Background(p.Popover).Border(1, p.Border).Clip().
			FloatShadow(0, 16, 44, 0, popShade(p)).FloatShadow(0, 2, 8, 0, popShadeNear(p))
		panel.Children(func() {
			for i, v := range h.rows {
				row := ui.ButtonBase(c.Key("bp-hist-"+v.URL)).FillWidth().Height(26).Padding(0, 6.5).Gap(6.5).
					Radius(radiusSm).AlignItems(ui.Center).Label(v.URL)
				hov := row.Hovered()
				if hov || i == h.sel {
					row.Background(p.Accent)
				}
				row.Children(func() {
					ui.Icon(c, bpIGlobe).Size(9.75, 9.75).Shrink(0).TextColor(p.MutedForeground)
					title := strings.TrimSpace(v.Title)
					bare := bpBareURL(v.URL)
					if title == "" {
						title, bare = bare, ""
					}
					ui.Text(c, title).FontSize(textXs).LineHeight(lhXs).TextColor(p.PopoverForeground).
						MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
					if bare != "" {
						ui.Text(c, bare).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).
							MaxLines(1).Ellipsis("…").Shrink(2).MinWidth(0)
					}
					ui.Box(c).Grow(1)
					if hov || i == h.sel {
						x := ui.ButtonBase(c.Key("x")).Size(16.25, 16.25).Shrink(0).Radius(radiusXs).
							Justify(ui.Center).AlignItems(ui.Center).Label(i18n.T("browser.forgetPage", "Remove from history"))
						if x.Hovered() {
							x.Background(p.Muted)
						}
						x.Children(func() { ui.Icon(c, bpIX).Size(9.75, 9.75).TextColor(p.MutedForeground) })
						if x.Clicked() {
							h.forget(v.URL)
							return
						}
					}
				})
				if row.Clicked() && picked == "" {
					picked = v.URL
				}
			}
		})
	})
	h.hover = panel.Hovered()
	if panel.OverlayShortcut(0, ui.KeyEscape) { // the bar keeps the focus and the text
		h.open, h.hover = false, false
	}
	if picked != "" {
		h.open, h.hover = false, false
	}
	return picked
}

// close hides the list, leaving it closed while the bar shows text.
func (h *bpHistoryState) close(text string) {
	h.open, h.query, h.sel, h.hover = false, text, -1, false
}
