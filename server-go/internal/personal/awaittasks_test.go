package personal

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

type taskHost struct {
	textHost
	n *int
}

func (h taskHost) BackgroundTasks(string) int { return *h.n }

// A run whose turn left a Task agent working is not done: the turn the
// agent's end resumes gives the answer (Discord: jujuxia).
func TestRunWaitsForBackgroundTasks(t *testing.T) {
	ctx := context.Background()
	_, h, dir := newTurnAgent(t, `{"settings":{"threadId":"main"}}`)
	n := 1
	a := New(dir, taskHost{textHost{h}, &n})
	a.now = func() time.Time { return fixedNow }
	a.sleep = func(time.Duration) {}
	run, err := a.Dispatch(ctx, DispatchInput{Title: "Side task", Task: "do something"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, func() bool { return len(h.turns) == 1 })
	th := sv(run, "threadId")
	a.ThreadEvent(ctx, "generation_completed", obj("threadId", th, "source", "dispatch", "assistantMessageId", "a1"))
	got := a.GetRun(sv(run, "id"))
	if got.Val("status") != "running" || got.Val("awaitingTasks") != float64(1) || got.Val("reportMessageId") != nil {
		t.Fatalf("finished with a Task agent still working: %s", jsonx.MarshalString(got))
	}
	n = 0
	a.ThreadEvent(ctx, "generation_completed", obj("threadId", th, "source", "background-resume", "assistantMessageId", "a2"))
	got = a.GetRun(sv(run, "id"))
	if got.Val("status") != "done" || got.Val("awaitingTasks") != nil {
		t.Fatalf("not done after the resumed turn: %s", jsonx.MarshalString(got))
	}
}
