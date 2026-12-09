package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestFetchKeepsSentMessageAboveItsReply (X: @JonahFu): after a compaction
// the next reply's thinking showed as answer text at the end of the answer
// before it, with the user's message under the reply. A fetch requested
// before the send came back without the message (it was written live after
// the request) but with the compaction indicator and the reply after it;
// the ledger kept the message, at the end of the list. The reply was no
// longer the live tail, so its reasoning was promoted to body text and it
// read as part of the answer above.
func TestFetchKeepsSentMessageAboveItsReply(t *testing.T) {
	row := func(id, role string, parts ...api.Part) api.Message {
		return api.Message{ID: id, ThreadID: "t", Message: api.UIMessage{ID: id, Role: role, Parts: parts}}
	}
	text := func(s string) api.Part { return api.Part{Type: "text", Text: s} }
	a := &App{states: map[string]*threadState{}}
	ts := a.state("t")
	a.applySnapshot(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t"}, Messages: []api.Message{
		row("u1", "user", text("first")), row("a1", "assistant", text("first answer")),
	}}, nowMs()-10)

	requestedAt := nowMs() - 1 // a refetch goes out before the send
	a.sendTo("t", "next question")
	oid := ts.data.Messages[len(ts.data.Messages)-1].ID
	u2 := row("u2", "user", text("next question"))
	u2.Metadata.OptimisticID = oid
	a.onMessage(u2, true)
	c := row("c1", "assistant", text("Compacted 4 messages"))
	c.Metadata.Extra = map[string]json.RawMessage{"isCompactionIndicator": json.RawMessage("true")}
	a.onMessage(c, true)
	a2 := row("a2", "assistant", api.Part{Type: "reasoning", Text: "thinking about it"})
	a.onMessage(a2, true)

	// The refetch lands: the indicator and the reply, not the message.
	a.applySnapshot(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t"}, Messages: []api.Message{
		row("u1", "user", text("first")), row("a1", "assistant", text("first answer")), c, a2,
	}}, requestedAt)

	var got []string
	for _, m := range ts.data.Messages {
		got = append(got, m.ID)
	}
	want := []string{"u1", "a1", "u2", "c1", "a2"}
	if len(got) != len(want) {
		t.Fatalf("messages %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("messages %v, want %v", got, want)
		}
	}
	if tail := n1LiveTailIndex(ts.data.Messages, true); ts.data.Messages[tail].ID != "a2" {
		t.Fatalf("live tail is %s, want the reply a2", ts.data.Messages[tail].ID)
	}
}
