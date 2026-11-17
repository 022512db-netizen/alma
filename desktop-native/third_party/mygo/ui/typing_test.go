package ui

import "testing"

// Typing tells a field that takes typing from any other focus.
func TestTyping(t *testing.T) {
	var field, ro string
	var typing bool
	tt := NewTester(func(c *Context) {
		Column(c).Children(func() {
			TextInputBase(c.Key("f"), &field).Label("field").Width(200)
			TextInputBase(c.Key("r"), &ro).Label("read only").Width(200).ReadOnly(true)
			Button(c.Key("b"), "button")
		})
		typing = c.Typing()
	}, 400, 300)
	tt.Frame()
	if typing {
		t.Fatal("nothing focused, yet typing")
	}
	for _, s := range []struct {
		click string
		want  bool
	}{{"field", true}, {"button", false}, {"read only", false}, {"field", true}} {
		if err := tt.Click(s.click); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if typing != s.want {
			t.Fatalf("focus on %s: typing %v, want %v", s.click, typing, s.want)
		}
	}
}
