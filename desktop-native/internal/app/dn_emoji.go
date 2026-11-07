package app

import (
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The emoji picker's two missing behaviors next to emoji-picker-react:
//
//   - "Frequently Used" lives in localStorage under epr_suggested as
//     [{unified, original, count}], most recent first, at most 14. The
//     native app keeps the same list under the same key in its local
//     prefs file (artPrefGet / artPrefSet, ui-prefs.json), so recents
//     survive a restart.
//   - Keyboard: in the search field Down goes to the first visible emoji
//     and Enter picks it; in the grid Left/Right step through the emojis
//     across categories, Up/Down move a row keeping the column (crossing
//     into the neighboring category as visibleEmojiOneRow{Up,Down} do), Up
//     from the first row goes back to the field, Enter picks. The focus
//     stays in the field natively, so the "focused" emoji is a cursor drawn
//     with the library's --epr-focus-bg-color. Without a search the library
//     goes from the field to the category nav first; here it goes straight
//     to the grid.

const dnEprSuggestedKey = "epr_suggested"

type dnEprSuggested struct {
	Unified  string `json:"unified"`
	Original string `json:"original"`
	Count    int    `json:"count"`
}

// dnEmojiKbd is the keyboard cursor in the grid: cat/k index the view's
// categories, valid while on and the query is q.
type dnEmojiKbd struct {
	on     bool
	cat, k int
	q      string
}

var dnEmojiRecentsOnce sync.Once

// dnEmojiUnified is the library's unified code of e: its code points in
// lowercase hex joined with "-".
func dnEmojiUnified(e string) string {
	var b strings.Builder
	for i, r := range e {
		if i > 0 {
			b.WriteByte('-')
		}
		b.WriteString(strconv.FormatInt(int64(r), 16))
	}
	return b.String()
}

// dnEmojiRecentsLoad fills szRecents from the prefs once the emoji table is
// built; entries the table lacks (another skin tone) are dropped.
func dnEmojiRecentsLoad() {
	dnEmojiRecentsOnce.Do(func() {
		var saved []dnEprSuggested
		if !artPrefGet(dnEprSuggestedKey, &saved) || len(saved) == 0 {
			return
		}
		by := make(map[string]int, len(szEmojiAll))
		for i, e := range szEmojiAll {
			by[dnEmojiUnified(e.s)] = i
		}
		szRecentMu.Lock()
		defer szRecentMu.Unlock()
		if len(szRecents) > 0 {
			return
		}
		for _, s := range saved {
			if idx, ok := by[s.Unified]; ok && s.Count > 0 && len(szRecents) < 14 {
				szRecents = append(szRecents, szRecent{idx: idx, count: s.Count})
			}
		}
		szRecentGen++
	})
}

// dnEmojiRecentsSave writes rs (szRecentMu held by the caller) to prefs.
func dnEmojiRecentsSave(rs []szRecent) {
	out := make([]dnEprSuggested, 0, len(rs))
	for _, r := range rs {
		u := dnEmojiUnified(szEmojiAll[r.idx].s)
		out = append(out, dnEprSuggested{Unified: u, Original: u, Count: r.count})
	}
	artPrefSet(dnEprSuggestedKey, out)
}

// dnEmojiFocusBG is --epr-focus-bg-color.
func dnEmojiFocusBG(dark bool) ui.Color {
	if dark {
		return ui.Hex("#474747")
	}
	return ui.Hex("#e0f0ff")
}

// at reports whether the cursor is on cats[i].items[k].
func (kb *dnEmojiKbd) at(q string, i, k int) bool {
	return kb.on && kb.q == q && kb.cat == i && kb.k == k
}

// dnEmojiKeys handles the picker's keys on its search field in. starts are
// the categories' tops in the body's content, cols the cells per row,
// bodyH the body's height.
func dnEmojiKeys(c *ui.Context, in ui.Element, st *szEmojiState, cats []szEmojiCat, cols int, starts []float32, bodyH float32, pick func(string)) {
	x1EmojiSpace(c, st, cats, starts, pick) // x1_emoji.go: Space clicks the focused button
	q := st.Q
	kb := &st.dnKbd
	if kb.on && (kb.q != q || kb.cat >= len(cats) || kb.k >= len(cats[kb.cat].items)) {
		kb.on = false
	}
	cellTop := func(i, k int) float32 { return starts[i] + szLabelH + float32(k/cols)*szCell }
	// scrollEmojiAboveLabel, and down into view.
	reveal := func() {
		ry := cellTop(kb.cat, kb.k)
		if ry-szLabelH < st.scroll.Y {
			st.scroll.Y = ry - szLabelH
		} else if ry+szCell > st.scroll.Y+bodyH {
			st.scroll.Y = ry + szCell - bodyH
		}
		if st.scroll.Y < 0 {
			st.scroll.Y = 0
		}
	}
	firstVisible := func() bool {
		for i, cat := range cats {
			for k := range cat.items {
				if cellTop(i, k)+szCell*0.9 > st.scroll.Y {
					kb.on, kb.cat, kb.k, kb.q = true, i, k, q
					return true
				}
			}
		}
		return false
	}
	choose := func() {
		idx := cats[kb.cat].items[kb.k]
		szEmojiRecord(idx)
		pick(szEmojiAll[idx].s)
	}
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods&(ui.Ctrl|ui.Super|ui.Alt) != 0 {
			return false
		}
		if fxEmojiNavKey(st, k, func() { // fx_emoji_nav.go: the category nav stop
			if firstVisible() {
				reveal()
			}
		}, func(i int) { fxEmojiNavScroll(st, cats, starts, i) }) {
			c.Invalidate()
			return true
		}
		if !kb.on {
			switch k.Key {
			case ui.KeyDown:
				if firstVisible() {
					reveal()
				}
			case ui.KeyEnter:
				if firstVisible() {
					choose()
					kb.on = false
				}
			default:
				return false
			}
			c.Invalidate()
			return true
		}
		items := func(i int) int { return len(cats[i].items) }
		switch k.Key {
		case ui.KeyRight:
			if kb.k+1 < items(kb.cat) {
				kb.k++
			} else if kb.cat+1 < len(cats) {
				kb.cat, kb.k = kb.cat+1, 0
			}
		case ui.KeyLeft:
			if kb.k > 0 {
				kb.k--
			} else if kb.cat > 0 {
				kb.cat--
				kb.k = items(kb.cat) - 1
			}
		case ui.KeyDown:
			col := kb.k % cols
			if (kb.k/cols+1)*cols < items(kb.cat) {
				kb.k = min(kb.k+cols, items(kb.cat)-1)
			} else if kb.cat+1 < len(cats) {
				kb.cat++
				kb.k = min(col, items(kb.cat)-1)
			}
		case ui.KeyUp:
			col := kb.k % cols
			if kb.k >= cols {
				kb.k -= cols
			} else if kb.cat > 0 {
				kb.cat--
				n := items(kb.cat)
				last := (n - 1) / cols * cols
				kb.k = min(last+col, n-1)
			} else {
				kb.on = false
				if fxEmojiIdle(q) {
					fxEmojiNavEnter(st) // fx_emoji_nav.go: goUpFromBody
				}
			}
		case ui.KeyEnter:
			choose()
			kb.on = false
			c.Invalidate()
			return true
		default:
			return false
		}
		if kb.on {
			reveal()
		}
		c.Invalidate()
		return true
	})
}
