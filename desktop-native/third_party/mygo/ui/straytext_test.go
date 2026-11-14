package ui

import "testing"

func TestStrayText(t *testing.T) {
	var field, got string
	focus := false
	tt := NewTester(func(c *Context) {
		Column(c).Children(func() {
			in := TextInputBase(c, &field).Label("field")
			if focus {
				in.Focus()
				focus = false
			}
			got += c.StrayText()
		})
	}, 400, 300)
	tt.Frame()
	tt.Type("hi")
	tt.Frame()
	if got != "hi" || field != "" {
		t.Fatalf("nothing focused: stray %q, field %q", got, field)
	}
	tt.Frame()
	if got != "hi" {
		t.Fatalf("the stray text came twice: %q", got)
	}
	focus = true
	tt.Frame()
	tt.Type("yo")
	tt.Frame()
	if got != "hi" || field != "yo" {
		t.Fatalf("focused field: stray %q, field %q", got, field)
	}
}
