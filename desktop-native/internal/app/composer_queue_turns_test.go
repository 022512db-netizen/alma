package app

// Queued messages go out one after another, each a turn of its own; only
// the header's send-now sends them together (Discord: 毛丁).

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// queueApp is a loaded chat with rows queued behind a running reply. What
// the app posts to the UI thread waits on the channel.
func queueApp(t *testing.T, rows ...string) (*App, *threadState, chan func()) {
	t.Helper()
	a, ts := liveApp()
	t.Cleanup(a.Close)
	posts := make(chan func(), 256)
	a.post = func(fn func()) {
		select {
		case posts <- fn:
		default:
		}
	}
	a.cmpInit()
	a.defaultModel = "p:m"
	a.socket = &api.Socket{} // not connected: a write fails, on the channel
	a.cmp.lastKey = "t1"
	a.generating["t1"] = true
	for _, r := range rows {
		a.cmpEnqueue("t1", r, nil)
	}
	return a, ts, posts
}

func queuedTexts(a *App) string {
	var out []string
	for _, m := range a.cmp.queue["t1"] {
		out = append(out, m.content)
	}
	return strings.Join(out, "|")
}

func sentTexts(ts *threadState) string {
	var out []string
	for i := range ts.data.Messages {
		if m := &ts.data.Messages[i]; m.Role() == "user" {
			out = append(out, messageText(m))
		}
	}
	return strings.Join(out, "|")
}

func TestQueuedMessagesGoOneTurnEach(t *testing.T) {
	a, ts, _ := queueApp(t, "one", "two", "three")
	for i, want := range []struct{ sent, left string }{
		{"one", "two|three"},
		{"one|two", "three"},
		{"one|two|three", ""},
	} {
		delete(a.generating, "t1")
		time.Sleep(2 * time.Millisecond) // a bubble's id is its millisecond
		a.cmpFlush("t1")
		if got := sentTexts(ts); got != want.sent {
			t.Fatalf("turn %d sent %q, want %q", i+1, got, want.sent)
		}
		if got := queuedTexts(a); got != want.left {
			t.Fatalf("turn %d left %q, want %q", i+1, got, want.left)
		}
		if !a.generating["t1"] {
			t.Fatalf("turn %d is not running", i+1)
		}
	}
}

// The row being edited stays open while the one before it goes.
func TestQueuedEditOutlivesTheRowBefore(t *testing.T) {
	a, _, _ := queueApp(t, "one", "two")
	a.cmp.editID = a.cmp.queue["t1"][1].id
	delete(a.generating, "t1")
	a.cmpFlush("t1")
	if a.cmp.editID == "" {
		t.Fatal("sending the first row closed the second one's editor")
	}
	delete(a.generating, "t1")
	a.cmpFlush("t1")
	if a.cmp.editID != "" {
		t.Fatal("a row that was sent is still being edited")
	}
}

func TestSendNowSendsTheWholeQueue(t *testing.T) {
	a, ts, _ := queueApp(t, "one", "two")
	a.cmpSendNow("t1") // stops the reply first
	if got := queuedTexts(a); got != "one|two" {
		t.Fatalf("queue %q while the reply is stopping", got)
	}
	delete(a.generating, "t1")
	a.cmpFlush("t1") // the stopped turn's end
	if got := sentTexts(ts); got != "one\n\ntwo" {
		t.Fatalf("sent %q, want both as one message", got)
	}
	// That was this queue's; the next one goes a row at a time again.
	a.cmpEnqueue("t1", "three", nil)
	a.cmpEnqueue("t1", "four", nil)
	delete(a.generating, "t1")
	a.cmpFlush("t1")
	if got := queuedTexts(a); got != "four" {
		t.Fatalf("queue %q after the next turn, want four", got)
	}
}

func TestQueuedMessageNotSentGoesBackToTheHead(t *testing.T) {
	a, ts, posts := queueApp(t, "one", "two")
	delete(a.generating, "t1")
	a.cmpFlush("t1")
	for deadline := time.After(10 * time.Second); queuedTexts(a) != "one|two"; {
		select {
		case fn := <-posts:
			fn()
		case <-deadline:
			t.Fatalf("queue %q after a failed send, want one|two", queuedTexts(a))
		}
	}
	if got := sentTexts(ts); got != "" {
		t.Fatalf("the unsent message is still in the chat: %q", got)
	}
}
