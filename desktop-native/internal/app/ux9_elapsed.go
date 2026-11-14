package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// fmtElapsed reads a span of seconds the way a clock does: 45s, 3m 05s,
// 1h 02m — the seconds padded so the label doesn't jitter while it ticks.
func fmtElapsed(sec int64) string {
	sec = max(0, sec)
	switch m := sec / 60; {
	case m == 0:
		return fmt.Sprintf("%ds", sec)
	case m < 60:
		return fmt.Sprintf("%dm %02ds", m, sec%60)
	default:
		return fmt.Sprintf("%dh %02dm", m/60, m%60)
	}
}

// ux9TitleTip gives a row its full title as a tooltip when the line cuts
// it short, as Finder does — and nothing when the whole title shows.
func ux9TitleTip(c *ui.Context, row, text ui.Element, title string) {
	w := text.LayoutBounds().W
	if w <= 0 {
		return
	}
	if full, _ := c.MeasureText(0, ui.Span{Text: title, Size: textSm, Weight: 500}); full > w+0.5 {
		row.Tooltip(title)
	}
}

// The tool-model reminder: its saved dismissal, and its place under the
// thread header.
const (
	ux9ReminderKey = "alma.toolModelReminder.dismissed"
	ux9ReminderTop = 52
)
