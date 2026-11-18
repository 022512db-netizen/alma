package app

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A reply notifies only once its thread has gone quiet: a run that
// starts within the grace (a background task's wake, a queued message)
// drops the earlier one, and only the last run's end notifies (T3Code's
// inbox, ThreadNotificationCoordinator).
func TestReplyNotifiesOnceWorkSettles(t *testing.T) {
	defer func(o *App, g time.Duration, f func(*App, string, string, string)) {
		qwNt.owner, qwNtSettleGrace, qwNtFireReply = o, g, f
	}(qwNt.owner, qwNtSettleGrace, qwNtFireReply)
	var mu sync.Mutex
	var fired []string
	qwNtFireReply = func(_ *App, _, msg, _ string) {
		mu.Lock()
		fired = append(fired, msg)
		mu.Unlock()
	}
	qwNtSettleGrace = 80 * time.Millisecond
	var amu sync.Mutex
	a := &App{threads: []api.Thread{{ID: "w"}}, generating: map[string]bool{}}
	a.post = func(fn func()) { amu.Lock(); fn(); amu.Unlock() }
	qwNt.owner = nil
	send := func(typ string, d map[string]any) {
		b, _ := json.Marshal(d)
		amu.Lock()
		a.qwNtOnEvent(api.Event{Type: typ, Data: b})
		amu.Unlock()
	}
	send("generation_completed", map[string]any{"threadId": "w", "assistantMessageId": "step1"})
	send("thread_generating", map[string]any{"id": "w", "isGenerating": true})
	send("generation_completed", map[string]any{"threadId": "w", "assistantMessageId": "step2"})
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	got := append([]string(nil), fired...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "step2" {
		t.Fatalf("notified %v, want only the last step", got)
	}
}
