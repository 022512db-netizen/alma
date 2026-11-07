package ui

// backdropBlurPainter paints the backdrop blur of an element
// (Element.BackdropBlur), as RegisterBackdropBlur sets it.
var backdropBlurPainter func(p *Painter, box Rect, radii [4]float32, sigma float32)

// RegisterBackdropBlur sets what paints Element.BackdropBlur: fn paints
// what is under box, rounded by radii, in DIPs, blurred by sigma DIPs.
// Package plugins/glass registers its blur when it is linked; a package
// of this module's effects is the only one that should.
func RegisterBackdropBlur(fn func(p *Painter, box Rect, radii [4]float32, sigma float32)) {
	backdropBlurPainter = fn
}

// backdropBlur paints the backdrop blur of the box rounded by radii, in
// DIPs, by sigma DIPs, under what the element paints.
func (p *Painter) backdropBlur(box Rect, radii [4]float32, sigma float32) {
	if fn := backdropBlurPainter; fn != nil && box.W > 0 && box.H > 0 {
		fn(p, box, radii, sigma)
	}
}
