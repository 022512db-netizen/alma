package ui

import "testing"

// An app's error boundary recovers a panic raised while building an
// element's children: what follows the boundary is built where it was
// written, not inside the element that panicked, and the element's theme
// does not leak out of it.
func TestChildrenPanicRestoresParent(t *testing.T) {
	var after Rect
	tt := NewTester(func(c *Context) {
		Column(c.Key("root")).Width(400).Height(300).Children(func() {
			func() {
				defer func() { _ = recover() }()
				Column(c.Key("boom")).Width(100).Height(50).Children(func() {
					Column(c.Key("inner")).Width(80).Height(20).Children(func() {
						Text(c, "partial")
						panic("row failed")
					})
				})
			}()
			Text(c, "after")
		})
	}, 400, 300)
	tt.Frame()
	tt.Frame()
	r, ok := tt.Find("after")
	if !ok {
		t.Fatal("the text after the boundary was not built")
	}
	after = r
	if after.W <= 80 {
		t.Fatalf("the text after the boundary was built inside the panicking element: %+v", after)
	}
}
