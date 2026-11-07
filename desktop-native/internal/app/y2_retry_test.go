package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func y2Msgs(roles ...string) []api.Message {
	out := make([]api.Message, len(roles))
	for i, r := range roles {
		out[i] = api.Message{ID: "m" + string(rune('0'+i)), Message: api.UIMessage{Role: r}}
	}
	return out
}

// Chat.tsx retryingMessageId: the retried message and what follows hide at
// once, its removal is a pending replacement, and the retry ends on turn
// completion or error (clearing the mark) or when the message is replaced
// (keeping it for the vanish guard).
func TestY2Retry(t *testing.T) {
	a := New()
	a.current = "t1"
	ts := a.state("t1")
	msgs := y2Msgs("user", "assistant", "user", "assistant")
	a.y2Sync()
	a.y2.toolStage, a.y2.toolMsg = "analyzing", "Choosing tools..."
	a.y2RetryStart("t1", "m3")
	if a.y2.toolStage != "" || !ts.ledger.IsPendingReplacement("m3") {
		t.Fatal("retry start kept the stages or did not mark the replacement")
	}
	if v := a.y2VisibleMsgs(ts, msgs); len(v) != 3 || v[2].Role() != "user" {
		t.Fatalf("visible %d", len(v))
	}
	// Turn completion clears it and the mark; a reset sync does not.
	a.handleEvent(api.Event{Type: "thread_generating", Data: json.RawMessage(`{"id":"t1","isGenerating":false,"reason":"reset"}`)})
	if a.y2.retrying == "" {
		t.Fatal("reset sync ended the retry")
	}
	a.handleEvent(api.Event{Type: "thread_generating", Data: json.RawMessage(`{"id":"t1","isGenerating":false}`)})
	if a.y2.retrying != "" || ts.ledger.IsPendingReplacement("m3") {
		t.Fatal("turn completion did not end the retry")
	}
	if v := a.y2VisibleMsgs(ts, msgs); len(v) != 4 {
		t.Fatalf("after completion visible %d", len(v))
	}
	// An error ends it too.
	a.y2RetryStart("t1", "m1")
	a.handleEvent(api.Event{Type: "generation_error", Data: json.RawMessage(`{"threadId":"t1","error":"boom"}`)})
	if a.y2.retrying != "" || ts.ledger.IsPendingReplacement("m1") {
		t.Fatal("error did not end the retry")
	}
	// Replaced: the retry ends, the pending mark stays.
	a.y2RetryStart("t1", "m3")
	if v := a.y2VisibleMsgs(ts, msgs[:3]); len(v) != 3 || a.y2.retrying != "" || !ts.ledger.IsPendingReplacement("m3") {
		t.Fatal("replacement did not end the retry, or cleared the mark")
	}
	// A thread switch drops it.
	a.y2RetryStart("t1", "m3")
	a.current = "t2"
	if v := a.y2VisibleMsgs(ts, msgs); len(v) != 4 || a.y2.retrying != "" {
		t.Fatal("retry leaked across threads")
	}
}

// TypingIndicator picks the orb kind in the same branch as the label.
func TestY2TypingKind(t *testing.T) {
	a := New()
	a.current = "t1"
	a.y2Sync()
	kind := func() y2OrbKind { _, k, _ := a.y2Typing(); return k }
	if kind() != y2OrbThinking {
		t.Fatal("idle")
	}
	a.y2.toolStage, a.y2.toolMsg = "analyzing", "Choosing tools..."
	if kind() != y2OrbChoosingTools {
		t.Fatal("tools")
	}
	a.y2.skillStage, a.y2.skillMsg = "analyzing", "Choosing skills..."
	if kind() != y2OrbChoosingSkills {
		t.Fatal("skills")
	}
	a.y2.skillStage = "ready" // a conclusive echo falls through
	if kind() != y2OrbChoosingTools {
		t.Fatal("ready skills")
	}
	a.y2.memStage, a.y2.memMsg = "retrieving", "Searching"
	if kind() != y2OrbSearchingMemory {
		t.Fatal("memory")
	}
	a.y2.info = &y2CompactionInfo{count: 2, saved: 10}
	if kind() != y2OrbThinking {
		t.Fatal("compacted")
	}
	a.cv.compacting = true
	if kind() != y2OrbCompacting {
		t.Fatal("compacting")
	}
}
