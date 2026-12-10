package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// An answered question keeps the width it was asked at: the summary card
// spans the conversation as the question card spanned the composer
// (Discord: WuSix: it fell back to 468 wide once answered).
func TestAskSummaryCardSpansConversation(t *testing.T) {
	a, _ := liveApp()
	rows := []msgQSummaryRow{{q: api.Question{Question: "Which one?", Options: []api.QuestionOption{{Label: "A"}, {Label: "B"}}}}}
	const W = 900
	tt := ui.NewTester(func(c *ui.Context) {
		pl := a.palette(c)
		ui.Column(c).Fill().Padding(20).Background(pl.Background).Children(func() {
			a.msgQSummaryCard(c, pl, "call1", rows, true)
		})
	}, W, 400)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	d, ok := tt.Find("Dismissed")
	if !ok {
		t.Fatalf("no Dismissed: %v", tt.Texts())
	}
	if d.X+d.W < W-20-40 {
		t.Fatalf("the card ends near x=%v, short of the %v-wide conversation", d.X+d.W, W-40)
	}
}
