package ui

import "testing"

// Two rich texts that share one state, as a duplicate key outside a
// Tester gives them, lay out and paint each its own spans: the second to
// lay out leaves the styles of its spans in the state's cache, which the
// first must not paint its spans by. When the first had fewer spans than
// the second, its backgrounds read past the second's styles and panicked
// (index out of range in spanPaint.backgrounds), closing the app.
func TestRichTextSharedStatePaintsOwnSpans(t *testing.T) {
	dup := false
	tt := NewTester(func(c *Context) {
		Column(c.Key("root")).Width(400).Height(300).Children(func() {
			if !dup {
				return
			}
			RichText(c,
				Span{Text: "abcde", Color: Color{R: 1, A: 1}},
			).Key("same")
			RichText(c,
				Span{Text: "a", Background: Color{R: 1, A: 1}},
				Span{Text: "b", Color: Color{G: 1, A: 1}},
				Span{Text: "c", Background: Color{B: 1, A: 1}},
				Span{Text: "d", Background: Color{R: 1, A: 1}, BackgroundPadding: 2},
				Span{Text: "e", Background: Color{G: 1, A: 1}},
			).Key("same")
		})
	}, 400, 300)
	tt.rt.strict = false
	dup = true
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !tt.HasText("abcde") {
		t.Fatalf("texts: %v", tt.Texts())
	}
}
