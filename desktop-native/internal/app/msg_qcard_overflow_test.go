package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A question with many options keeps Submit in the window: the options
// scroll inside the card (Discord: minori: they ran the card past the
// window's bottom, and Submit and Next with it).
func TestQuestionCardManyOptionsKeepsSubmit(t *testing.T) {
	a, ts := liveApp()
	s := a.msgPending()
	var opts []api.QuestionOption
	for i := 0; i < 16; i++ {
		opts = append(opts, api.QuestionOption{Label: "Option " + itoa(i+1), Description: "What this option does, in a line or two of description."})
	}
	s.questions = []api.QuestionRequest{{RequestID: "R", ThreadID: ts.id, Questions: []api.Question{
		{Question: "Which ones?", MultiSelect: true, Options: opts},
	}}}
	const H = 640
	view := func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Background(pl.Background).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0) // the conversation
			ui.Column(c).Shrink(0).Children(func() {
				a.msgQuestionCards(c, pl, ts)
				ui.Column(c).Height(110) // the composer
			})
		})
	}
	tt := ui.NewTester(view, 900, H)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText("Which ones?") {
		t.Fatalf("no card; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	r, ok := tt.Find("Submit")
	if !ok {
		t.Fatalf("no Submit; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	if r.Y+r.H > H-110 {
		t.Fatalf("Submit at %+v runs under the composer or off a %d-tall window", r, H)
	}
	if q, _ := tt.Find("Which ones?"); q.Y < 0 {
		t.Fatalf("the question %+v went off the top", q)
	}
	if err := tt.Click("Option 1"); err != nil {
		t.Fatalf("Option 1: %v", err)
	}
}

// The card spans the composer's width and an option's description sits
// on its label's line, so the card stays low over the conversation
// (Discord: chdwf: a 468-wide card left the right half empty and hid the
// draft it asked about).
func TestQuestionCardWideAndLow(t *testing.T) {
	a, ts := liveApp()
	s := a.msgPending()
	s.questions = []api.QuestionRequest{{RequestID: "R", ThreadID: ts.id, Questions: []api.Question{
		{Question: "Is the draft good?", Options: []api.QuestionOption{
			{Label: "Ship it (Recommended)", Description: "Keep the draft as it is"},
			{Label: "Shorten", Description: "- Cut the second half\n- Keep the summary"},
			{Label: "Rewrite"},
		}},
	}}}
	const W, H = 900, 760
	view := func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Background(pl.Background).Children(func() {
			ui.Column(c).Grow(1).MinHeight(0)
			ui.Column(c).Shrink(0).Children(func() {
				a.msgQuestionCards(c, pl, ts)
				ui.Column(c).Height(110)
			})
		})
	}
	tt := ui.NewTester(view, W, H)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	sub, ok := tt.Find("Submit")
	if !ok {
		t.Fatalf("no Submit; texts: %s", strings.Join(tt.Texts(), " | "))
	}
	if sub.X+sub.W < W-40 {
		t.Fatalf("Submit at %+v: the card stops short of the %d-wide composer", sub, W)
	}
	for _, c := range [][2]string{{"Ship it", "Keep the draft as it is"}, {"Shorten", "Cut the second half · Keep the summary"}} {
		l, ok1 := tt.Find(c[0])
		d, ok2 := tt.Find(c[1])
		if !ok1 || !ok2 {
			t.Fatalf("%q / %q missing; texts: %s", c[0], c[1], strings.Join(tt.Texts(), " | "))
		}
		// l is the option's button: one line tall, the description in it
		// to the right of the label.
		if l.H > 40 || d.X < l.X+60 || d.Y+d.H > l.Y+l.H {
			t.Fatalf("description %q at %+v is not beside its label in %+v", c[1], d, l)
		}
	}
	q, _ := tt.Find("Is the draft good?")
	if card := (sub.Y + sub.H) - q.Y; card > 230 {
		t.Fatalf("question to Submit stands %.0f tall for three short options", card)
	}
}
