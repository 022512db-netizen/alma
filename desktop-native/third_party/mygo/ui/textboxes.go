package ui

// TextBoxes returns the boxes, in window DIPs, of the elements the last
// frame showed with text or a label (the ones a Tester's Find sees),
// clipped as they showed, in the order they were laid out. It is for
// views that point at what is on screen, as a screenshot editor that
// suggests areas to redact. (alma patch)
func (c *Context) TextBoxes() []Rect {
	if c == nil || c.rt == nil {
		return nil
	}
	z := c.rt.zoomFactor()
	out := make([]Rect, 0, len(c.rt.labels))
	for _, n := range c.rt.labels {
		r := n.r
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		out = append(out, Rect{r.X * z, r.Y * z, r.W * z, r.H * z})
	}
	return out
}

// ImageBoxes returns the boxes, in window DIPs, of the images the last
// frame showed, clipped as they showed, in the order they were laid out.
// (alma patch)
func (c *Context) ImageBoxes() []Rect {
	if c == nil || c.rt == nil {
		return nil
	}
	z := c.rt.zoomFactor()
	out := make([]Rect, 0, len(c.rt.imageBoxes))
	for _, r := range c.rt.imageBoxes {
		out = append(out, Rect{r.X * z, r.Y * z, r.W * z, r.H * z})
	}
	return out
}

// MarkBlock marks e as one content block (a paragraph, quote, code block,
// list item or table cell, as a page's p/blockquote/pre/li/td), which
// BlockBoxes gives whole; with skip, as a box whose text is no content
// block (a table's header cells). (alma patch)
func MarkBlock(e Element, skip bool) {
	n := e.node()
	if n == nil {
		return
	}
	n.capBlock = 1
	if skip {
		n.capBlock = 2
	}
}

// BlockBoxes returns the boxes, in window DIPs, of the elements marked
// with MarkBlock the last frame showed, clipped as they showed, in the
// order they were laid out (outer blocks before the ones in them): the
// content blocks, and the boxes marked to skip. (alma patch)
func (c *Context) BlockBoxes() (blocks, skips []Rect) {
	if c == nil || c.rt == nil {
		return nil, nil
	}
	z := c.rt.zoomFactor()
	scale := func(rs []Rect) []Rect {
		out := make([]Rect, 0, len(rs))
		for _, r := range rs {
			out = append(out, Rect{r.X * z, r.Y * z, r.W * z, r.H * z})
		}
		return out
	}
	return scale(c.rt.blockBoxes), scale(c.rt.skipBoxes)
}

// CapTextBox is one of TextBoxes with what it shows. (alma patch)
type CapTextBox struct {
	Rect
	// Text is the element's text or label; a field's is its value.
	Text string
	// Field is a text field; Multiline one that takes several lines.
	Field, Multiline bool
	// InControl is set for a clickable element's text or label, and the
	// text of the elements in one (a button's).
	InControl bool
}

// CapTextBoxes is TextBoxes with each box's text, for views that pick
// content by what it says (a screenshot editor suggesting text to redact
// skips a button's label and text under three characters). (alma patch)
func (c *Context) CapTextBoxes() []CapTextBox {
	if c == nil || c.rt == nil {
		return nil
	}
	z := c.rt.zoomFactor()
	out := make([]CapTextBox, 0, len(c.rt.labels)+len(c.rt.capFields))
	for _, n := range append(c.rt.labels[:len(c.rt.labels):len(c.rt.labels)], c.rt.capFields...) {
		r := n.r
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		b := CapTextBox{Rect: Rect{r.X * z, r.Y * z, r.W * z, r.H * z}, Text: n.text, InControl: n.ctl}
		if n.ed != nil {
			b.Field, b.Multiline, b.Text = true, n.ed.multiline, n.ed.String()
		}
		out = append(out, b)
	}
	return out
}

// ScrollFill makes e, a ScrollHorizontal, lay its children out in its own
// width, as CSS's overflow-x: auto does, rather than in an unbounded one:
// they grow to fill it and shrink as far as their content lets them, and
// it scrolls only by what is still wider than it. A table that fills its
// column but scrolls once its cells can wrap no further. (alma patch)
func ScrollFill(e Element) {
	if n := e.node(); n != nil {
		n.scrollFill = true
	}
}

// MeasureTextMin returns the min-content width of spans of text: what
// their longest unbreakable run takes, as layout measures a text's least
// width, for what must not be narrower than its text, as a table's
// column. (alma patch)
func (c *Context) MeasureTextMin(spans ...Span) float32 {
	ctx := c.build()
	if ctx == nil {
		return 0
	}
	p := ctx.rt.richParams(ctx.theme, 0, spans)
	p.Width, p.NoBreakWords = 1, true
	return ctx.rt.text.Layout(p).Width
}
