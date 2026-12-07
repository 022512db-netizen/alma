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
