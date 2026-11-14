package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A secret field is masked until its eye is pressed, then shows what was
// typed, and masks it again on a second press.
func TestUx23Reveal(t *testing.T) {
	p := theme.Light()
	v, show := "sk-typed-secret", false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Gap(6.5).Width(400).Children(func() {
			ux23Mask(provInput(c.Key("in"), p, &v, ""), show).Grow(1)
			ux23Reveal(c, p, &show, swControlH)
		})
	}, 500, 100)
	tt.Frame()
	if _, ok := tt.Find("Hide"); ok || show {
		t.Fatal("the secret shows before the eye is pressed")
	}
	if err := tt.Click("Show"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Hide"); !show || !ok {
		t.Fatal("pressed, the secret is still masked")
	}
	if err := tt.Click("Hide"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Show"); show || !ok {
		t.Fatal("pressed again, the secret still shows")
	}
}
