package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A chat of thousands of messages costs a frame what a short one does: the
// message list builds what is on screen, not the whole thread (X,
// 2026-11-17: a chat of many turns crashed the app).
func TestChatLongThreadFrame(t *testing.T) {
	reply := "Here is the change.\n\n- one\n- two\n\n```go\nfunc f() int { return 1 }\n```\n\n" + strings.Repeat("A longer paragraph that explains it. ", 30)
	frame := func(n int) (time.Duration, int) {
		a, ts := liveApp()
		for i := 0; i < n; i++ {
			if i%2 == 0 {
				ts.data.Messages = append(ts.data.Messages, mustMsg(fmt.Sprint("m", i), "user", fmt.Sprintf("Question %d: keep going.", i), i))
			} else {
				ts.data.Messages = append(ts.data.Messages, mustMsg(fmt.Sprint("m", i), "assistant", reply, i))
			}
		}
		tt := ui.NewTester(a.View, 1100, 760)
		for i := 0; i < 20; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		start := time.Now()
		for i := 0; i < 10; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		built := 0
		for _, s := range tt.Texts() {
			if strings.HasPrefix(s, "Question ") {
				built++
			}
		}
		if !tt.HasText(fmt.Sprintf("Question %d: keep going.", n-2)) {
			t.Fatalf("%d messages: the last question is not shown", n)
		}
		return time.Since(start) / 10, built
	}
	short, _ := frame(40)
	long, built := frame(4000)
	t.Logf("a frame: 40 messages %v, 4000 messages %v (questions built %d)", short, long, built)
	if built > 40 {
		t.Fatalf("4000 messages: %d questions built", built)
	}
	if long > 2*short+50*time.Millisecond {
		t.Fatalf("a frame of 4000 messages took %v, of 40 %v", long, short)
	}
}
