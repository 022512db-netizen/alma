package herdr

import (
	"strconv"
	"strings"
)

// A list longer than the terminal shows it (Claude Code's /model, ten
// models at a time) is read a window at a time; its numbers count from the
// top of the whole list, so the windows seen go together by number, and
// the card lists every model seen instead of the ten in sight. A move to a
// row out of sight is the same arrow keys: the terminal scrolls to it
// (Discord: tuantuantrader).

// MergeScrolled is now with the rows of prev, the same list read in
// another window, around it; now itself when they aren't one list (another
// question, a label that differs, a gap between them).
func MergeScrolled(prev, now *PendingPrompt) *PendingPrompt {
	m, _ := scrollUnion(prev, now)
	return m
}

// SameScrolledList: a and b are windows of one list that scrolls, read
// where it was scrolled to (or one of them already merged): the same
// question when an answer is confirmed (IsSameAsk).
func SameScrolledList(a, b *PendingPrompt) bool {
	if a == nil || b == nil || a.MoreAbove+a.MoreBelow+b.MoreAbove+b.MoreBelow == 0 {
		return false
	}
	_, ok := scrollUnion(a, b)
	return ok
}

// scrollUnion is MergeScrolled; ok when prev and now are one list.
func scrollUnion(prev, now *PendingPrompt) (*PendingPrompt, bool) {
	if now == nil || prev == nil || now.Bare || now.FromCall || now.Submit != nil || prev.Submit != nil ||
		len(now.Options) == 0 || len(prev.Options) == 0 || !strPtrEq(prev.Question, now.Question) {
		return now, false
	}
	num := func(o PromptOption) int {
		n, err := strconv.Atoi(o.Number)
		if err != nil {
			return -1
		}
		return n
	}
	nowFirst, prevFirst := num(now.Options[0]), num(prev.Options[0])
	nowLast, prevLast := nowFirst+len(now.Options)-1, prevFirst+len(prev.Options)-1
	if nowFirst < 1 || prevFirst < 1 || prevLast+1 < nowFirst || nowLast+1 < prevFirst {
		return now, false
	}
	// The rows both have read the same: one list.
	for _, o := range now.Options {
		if k := num(o) - prevFirst; k >= 0 && k < len(prev.Options) && scrollLabel(prev.Options[k].Label) != scrollLabel(o.Label) {
			return now, false
		}
	}
	if nowFirst <= prevFirst && nowLast >= prevLast {
		return now, true // nothing more than now has
	}
	first, last := min(nowFirst, prevFirst), max(nowLast, prevLast)
	out := *now
	out.Options = make([]PromptOption, 0, last-first+1)
	for n := first; n <= last; n++ {
		if k := n - nowFirst; k >= 0 && k < len(now.Options) {
			out.Options = append(out.Options, now.Options[k])
			continue
		}
		o := prev.Options[n-prevFirst]
		o.Selected = false // the cursor is where now has it
		out.Options = append(out.Options, o)
	}
	out.MoreAbove = first - 1
	// The count under the rows in sight is to the end of the list.
	out.MoreBelow = max(0, nowLast+now.MoreBelow-last)
	out.Cursor = -1
	for i, o := range out.Options {
		if o.Selected {
			out.Cursor = out.RowOfOption(i)
			break
		}
	}
	return &out, true
}

// scrollLabel is a row's label without the tick Claude Code puts after the
// model in use, which moves with a choice.
func scrollLabel(s string) string {
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), "✓✔"))
}
