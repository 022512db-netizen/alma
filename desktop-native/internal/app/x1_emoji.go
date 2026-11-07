package app

// Space in the emoji picker's keyboard stops. emoji-picker-react moves the
// DOM focus onto the category buttons and the emoji buttons, and a focused
// <button> clicks on Space (as on Enter): a category scrolls to its
// section, an emoji is picked. Natively the focus stays in the search field
// (fx_emoji_nav.go), which types the Space as text before any key handler
// sees it (a typing key never reaches OnTextKey); so a query that grew by
// exactly " " while a nav button or an emoji held the library's focus is
// that Space: the query is put back and the button clicked.

import "github.com/egoist/mygo/ui"

// x1EmojiSpace runs before dnEmojiKeys reads the query; true when it took
// a Space.
func x1EmojiSpace(c *ui.Context, st *szEmojiState, cats []szEmojiCat, starts []float32, pick func(string)) bool {
	if n := &st.fxNav; n.i > 0 && st.Q == n.q+" " {
		st.Q = n.q
		fxEmojiNavScroll(st, cats, starts, n.i-1)
		c.Invalidate()
		return true
	}
	if kb := &st.dnKbd; kb.on && st.Q == kb.q+" " && kb.cat < len(cats) && kb.k < len(cats[kb.cat].items) {
		st.Q = kb.q
		idx := cats[kb.cat].items[kb.k]
		szEmojiRecord(idx)
		pick(szEmojiAll[idx].s)
		kb.on = false
		c.Invalidate()
		return true
	}
	return false
}
