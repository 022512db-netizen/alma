package app

// The vertical margins of a user bubble's reminder blocks: the note is
// my-1.5, the picked-elements card my-2 (msgReminderNote, msgPickedCard).
const (
	r1RemNoteMargin   = 4.875
	r1RemPickedMargin = 6.5
)

// r1RemCollapse collapses two adjacent block margins as CSS does: the gap
// between a block with bottom margin *prev and one with top margin cur is
// the larger of the two, not their sum. It returns the (negative) top
// margin that takes the smaller one back and records cur as the new
// bottom margin.
func r1RemCollapse(prev *float32, cur float32) float32 {
	d := min(*prev, cur)
	*prev = cur
	return -d
}
