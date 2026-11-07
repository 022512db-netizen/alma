package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// hdsHeadEllipsis is the [direction:rtl] truncate of HerdrDialogs' recent
// folders: when s does not fit in maxW it keeps the end ("…/projects/app")
// so the folder's own name stays visible.
func hdsHeadEllipsis(c *ui.Context, s string, size, maxW float32) string {
	span := ui.Span{Text: s, Font: theme.FontMono, Size: size}
	if w, _ := c.MeasureText(0, span); w <= maxW || maxW <= 0 {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r) // find the longest suffix that fits after "…"
	for lo < hi {
		mid := (lo + hi + 1) / 2
		span.Text = "…" + string(r[len(r)-mid:])
		if w, _ := c.MeasureText(0, span); w <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return "…" + string(r[len(r)-lo:])
}
