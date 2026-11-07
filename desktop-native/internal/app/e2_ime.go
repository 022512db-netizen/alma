package app

import "github.com/egoist/mygo/ui"

// e2ImeEnter is `if (e.key === 'Enter' && !e.nativeEvent.isComposing)`
// for a single-line input: an Enter that arrives while an input method is
// composing belongs to the input method (it commits the candidate), so the
// input takes it without submitting. mygo's editor would otherwise commit
// the composition and mark the input Submitted on the same key. Other keys
// pass through.
func e2ImeEnter(k ui.TextKey) bool {
	return k.Key == ui.KeyEnter && k.Composing()
}
