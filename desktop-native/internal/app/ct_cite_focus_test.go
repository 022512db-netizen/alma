package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// A cite's jump moves the focus to the cited response (T3Code #37813),
// unless a field is being typed in; the response holds it afterwards.
func TestCtFocusSource(t *testing.T) {
	var field string
	jump := false
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			ui.TextInputBase(c.Key("f"), &field).Label("field").Width(200)
			row := ui.Column(c.Key("src")).Label("source").Width(200).Height(40)
			ctKeepFocus(row)
			if jump {
				jump = false
				ctFocusSource(c, row)
			}
		})
	}, 400, 300)
	tt.Frame()

	jump = true
	tt.Frame()
	for i := 0; i < 3; i++ {
		tt.Frame()
		if !tt.Focused("source") {
			t.Fatalf("frame %d after the jump: the source does not hold the focus", i)
		}
	}

	if err := tt.Click("field"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	jump = true
	tt.Frame()
	tt.Frame()
	if tt.Focused("source") || !tt.Focused("field") {
		t.Fatal("the jump took the focus from the field being typed in")
	}
}

// In the chat, the click on the card ends with the focus in the cited
// response, not on the card.
func TestCtJumpFocusesSource(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)

	a, _ := ctScene(true)
	tt := ui.NewTester(a.View, 1200, 800)
	ctFrames(tt, 6)
	card := "Quote: " + ctSel
	if err := tt.Click(card); err != nil {
		t.Fatalf("no cite card: %v", err)
	}
	ctFrames(tt, 12)
	if f := a.n3aS().flash; f == nil || f.start.IsZero() {
		t.Fatal("the source's mark never started")
	}
	src := ""
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Moving them is safe") {
			src = s
			break
		}
	}
	if src == "" {
		t.Fatalf("source text not drawn: %q", tt.Texts())
	}
	if tt.Focused(card) || !tt.Focused(src) {
		t.Fatal("the focus did not move to the cited response")
	}
	ctFrames(tt, 120) // the mark ends; the focus stays
	if !tt.Focused(src) {
		t.Fatal("the cited response let the focus go")
	}
}
