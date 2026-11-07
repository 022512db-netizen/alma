package app

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// r3SelInset is how far below a body line's top Chrome's range rect starts:
// a Range's getBoundingClientRect bounds the inline boxes' content area
// (ascent + descent), centred in the 1.6 line by half-leading, while mygo's
// selection rect spans the whole line. SelectionReferenceToolbar raises the
// pill 36px above that content top.
var r3SelInset = sync.OnceValue(func() float32 {
	fm := ui.Font{Size: 13}.Metrics()
	in := (13*1.6 - (fm.Ascent + fm.Descent)) / 2
	if in < 0 || in > 6 {
		return 2
	}
	return in
})

// r3SelTop is the selection's top as Chrome's range rect reports it.
func r3SelTop(r ui.Rect) float32 { return r.Y + r3SelInset() }
