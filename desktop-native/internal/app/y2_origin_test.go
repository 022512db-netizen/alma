package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Cases from origin src/lib/generationError.test.ts (b4d6ced9).
func TestY2ThinkingBinding(t *testing.T) {
	raw := `messages.5.content.0: Invalid signature in thinking block. The block is bound to a different conversation. Remove the block, or set 'thinking.block_binding.prefix_mismatch_behavior' to "drop_block".`
	enc := func(v any) []byte { b, _ := json.Marshal(v); return b }
	for name, data := range map[string][]byte{
		"error":   enc(map[string]any{"error": raw}),
		"details": enc(map[string]any{"details": map[string]any{"message": raw, "statusCode": 400}}),
		"body":    enc(map[string]any{"error": "Bad request", "details": map[string]any{"responseBody": `{"error":{"message":"` + "bound to a different conversation" + `"}}`}}),
	} {
		if got := a1GenErrorText(data, "Generation failed"); got != y2ThinkingBindingMessage {
			t.Errorf("%s: %q", name, got)
		}
	}
	// The legacy string form: the text events.go derived.
	if got := a1GenErrorText([]byte(`not json`), raw); got != y2ThinkingBindingMessage {
		t.Errorf("string: %q", got)
	}
	// Anything else keeps the full diagnostics.
	if got := a1GenErrorText(enc(map[string]any{"error": "quota exceeded"}), "quota exceeded"); got == y2ThinkingBindingMessage {
		t.Errorf("unrelated error rewritten: %q", got)
	}
}

// Chat.tsx (8a9cf0d6): generating_snapshot's compacting list sets the open
// thread's Compacting state; a server without the field leaves it alone.
func TestY2SnapshotCompacting(t *testing.T) {
	a := New()
	a.current = "t1"
	snap := func(data string) { a.handleEvent(api.Event{Type: "generating_snapshot", Data: json.RawMessage(data)}) }

	a.handleEvent(api.Event{Type: "context_compaction_started", Data: json.RawMessage(`{"threadId":"t1","messageCount":9}`)})
	if !a.cv.compacting {
		t.Fatal("compaction start did not set compacting")
	}
	snap(`{"ids":[]}`) // an old server: no compacting field
	if !a.cv.compacting {
		t.Fatal("a snapshot without compacting cleared the state")
	}
	snap(`{"ids":[],"compacting":["other"]}`) // missed context_compacted
	if a.cv.compacting {
		t.Fatal("stuck Compacting not cleared by the snapshot")
	}
	snap(`{"ids":["t1"],"compacting":["t1"]}`)
	if !a.cv.compacting || !a.generating["t1"] {
		t.Fatal("snapshot did not restore Compacting / generating")
	}
	if l, _ := a.y2TypingLabel(); l != "Compacting context..." {
		t.Fatalf("label %q", l)
	}

	// The result chip, then the analysis progress (ready echoes are skipped).
	a.handleEvent(api.Event{Type: "context_compacted", Data: json.RawMessage(`{"threadId":"t1","originalTokens":5000,"compactedTokens":1200,"compactedMessageCount":6,"success":true}`)})
	if l, info := a.y2TypingLabel(); a.cv.compacting || info == nil || info.count != 6 || info.saved != 3800 || l != "Context Compacted" {
		t.Fatalf("after compacted: %q %+v", l, info)
	}
	a.y2SetInfo(nil)
	a.handleEvent(api.Event{Type: "memory_retrieval_progress", Data: json.RawMessage(`{"threadId":"t1","stage":"retrieving","message":"Searching"}`)})
	if l, _ := a.y2TypingLabel(); l != "Retrieving memories..." {
		t.Fatalf("memory label %q", l)
	}
	a.handleEvent(api.Event{Type: "memory_retrieval_progress", Data: json.RawMessage(`{"threadId":"t1","stage":"done","message":"3 memories"}`)})
	a.handleEvent(api.Event{Type: "skill_analysis_progress", Data: json.RawMessage(`{"threadId":"t1","stage":"ready","message":"Selected 2 skills"}`)})
	a.handleEvent(api.Event{Type: "tool_analysis_progress", Data: json.RawMessage(`{"threadId":"t1","stage":"analyzing","message":"Choosing tools..."}`)})
	if l, _ := a.y2TypingLabel(); l != "Choosing tools..." {
		t.Fatalf("tool label %q", l)
	}
	// A reset sync is not a turn end; a real one clears the stages.
	a.handleEvent(api.Event{Type: "thread_generating", Data: json.RawMessage(`{"id":"t1","isGenerating":false,"reason":"reset"}`)})
	if a.y2.toolStage == "" {
		t.Fatal("reset sync cleared the stages")
	}
	a.handleEvent(api.Event{Type: "thread_generating", Data: json.RawMessage(`{"id":"t1","isGenerating":false}`)})
	if l, _ := a.y2TypingLabel(); l != "Thinking..." {
		t.Fatalf("after turn end %q", l)
	}
	// A thread switch drops it all.
	a.handleEvent(api.Event{Type: "context_compacted", Data: json.RawMessage(`{"threadId":"t1","originalTokens":10,"compactedTokens":5,"compactedMessageCount":2,"success":true}`)})
	a.current = "t2"
	a.y2Sync()
	if a.y2.info != nil {
		t.Fatal("compaction info leaked across threads")
	}
}
