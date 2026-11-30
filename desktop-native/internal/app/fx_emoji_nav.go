package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// emoji-picker-react's category navigation as a keyboard stop, between the
// search field and the grid (useGoDownFromSearchInput / useGoUpFromBody /
// useCategoryNavigationKeyboardEvents):
//
//   - Down in the field goes to the first category button when nothing is
//     searched (in search mode straight to the first visible emoji);
//   - in the nav Left/Right move to the sibling button (no wrap), Up goes
//     back to the field, Down to the first visible emoji, Enter clicks the
//     button (scrolls to its category); letters and digits type into the
//     search (onType), which leaves the nav;
//   - Up from the grid's first row goes to the nav, not the field, when
//     nothing is searched;
//   - a clicked category button keeps the focus (Chromium focuses buttons
//     on click), so it wears the ring too.
//
// The focused button wears `:focus:before`: a 2px ring of
// --epr-category-icon-active-color, 2px outside the 30px button. The focus
// stays in the field natively; while the nav or the grid holds the
// library's focus the field is drawn unfocused, as it is blurred there.

// fxEmojiNav is the nav's keyboard cursor: i+1 of the szNavOrder button, 0
// when off; q is the query it was entered with.
type fxEmojiNav struct {
	i int
	q string
}

// fxEmojiNavOn reports whether the nav holds the focus for query q.
func (n *fxEmojiNav) on(q string) bool { return n.i > 0 && n.q == q }

// fxEmojiNavEnter focuses the first category button (focusCategoryNavigation).
func fxEmojiNavEnter(st *szEmojiState) {
	st.fxNav = fxEmojiNav{i: 1, q: st.Q}
	st.dnKbd.on = false
}

// fxEmojiNavKey handles k for the nav before the grid's own keys. toGrid
// focuses the first visible emoji; click scrolls to szNavOrder[i]'s
// category. It reports whether k was used.
func fxEmojiNavKey(st *szEmojiState, k ui.TextKey, toGrid func(), click func(i int)) bool {
	n := &st.fxNav
	if !n.on(st.Q) {
		n.i = 0
		// Down from the field, nothing searched: the nav first.
		if k.Key == ui.KeyDown && !st.dnKbd.on && fxEmojiIdle(st.Q) {
			fxEmojiNavEnter(st)
			return true
		}
		return false
	}
	switch k.Key {
	case ui.KeyUp:
		n.i = 0
	case ui.KeyLeft:
		if n.i > 1 {
			n.i--
		}
	case ui.KeyRight:
		if n.i < len(szNavOrder) {
			n.i++
		}
	case ui.KeyDown:
		n.i = 0
		toGrid()
	case ui.KeyEnter:
		click(n.i - 1)
	case ui.KeyEscape:
		n.i = 0 // the picker's Escape: back to the field
		return false
	default:
		return false
	}
	return true
}

// fxEmojiNavClicked is a category button taking the focus on click.
func fxEmojiNavClicked(st *szEmojiState, i int) {
	st.fxNav = fxEmojiNav{i: i + 1, q: st.Q}
	st.dnKbd.on = false
}

// fxEmojiFieldFocused is whether the search field is drawn focused: it is
// natively, unless the nav or the grid holds the library's focus.
func fxEmojiFieldFocused(in ui.Element, st *szEmojiState) bool {
	return in.Focused() && !st.fxNav.on(st.Q) && !(st.dnKbd.on && st.dnKbd.q == st.Q)
}

// fxEmojiNavRing draws the focus ring on button i, inside its Children.
func fxEmojiNavRing(c *ui.Context, st *szEmojiState, i int, dark bool) {
	if !st.fxNav.on(st.Q) || st.fxNav.i != i+1 {
		return
	}
	col := ui.Hex("#86a3be")
	if dark {
		col = ui.Hex("#5e7794")
	}
	ui.Box(c.Key("fxring")).Absolute().Top(-2).Left(-2).Size(34, 34).Radius(17).Border(2, col).PassThrough()
}

// fxEmojiNavScroll is the button's click: scrollCategoryIntoView.
func fxEmojiNavScroll(st *szEmojiState, cats []szEmojiCat, starts []float32, i int) {
	if i < 0 || i >= len(szNavOrder) {
		return
	}
	for k, cat := range cats {
		if cat.key == szNavOrder[i].key {
			st.scroll.Y = starts[k]
		}
	}
}

// fxEmojiIdle is the picker not in search mode.
func fxEmojiIdle(q string) bool { return strings.TrimSpace(q) == "" }
