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

// A button a click left the focus on keeps Space, but letters typed after
// it are stray: a view sends them on to its field.
func TestStrayTextFocusedButton(t *testing.T) {
	var got string
	tt := NewTester(func(c *Context) {
		Column(c).Children(func() {
			ButtonBase(c).Label("Back").Width(80).Height(30)
			got += c.StrayText()
		})
	}, 400, 300)
	tt.Frame()
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("Back") {
		t.Fatal("the click did not focus the button")
	}
	tt.Type(" ")
	tt.Frame()
	if got != "" {
		t.Fatalf("Space went stray: %q", got)
	}
	tt.Type("hi")
	tt.Frame()
	if got != "hi" {
		t.Fatalf("focused button: stray %q", got)
	}
}
