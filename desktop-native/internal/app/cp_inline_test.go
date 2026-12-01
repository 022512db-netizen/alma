package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestCpInline: a mid-turn compaction's indicator, stored after the whole
// reply, draws inside the reply where the kept tail starts, and its own
// row draws nothing (Discord: tangcuyu). One without a kept tail on its
// reply stays a row of its own.
func TestCpInline(t *testing.T) {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	reply := api.Message{ID: "th--r1", Message: api.UIMessage{ID: "r1", Role: "assistant", Parts: []api.Part{
		{Type: "step-start"}, {Type: "tool-Bash", ToolCallID: "c1", State: "output-available"},
		{Type: "step-start"}, {Type: "tool-Bash", ToolCallID: "c2", State: "output-available"},
		{Type: "step-start"}, {Type: "text", Text: "Done.", State: "done"},
	}}}
	reply.Metadata.Extra = map[string]json.RawMessage{"compactedPartsBefore": raw(2)}
	ind := api.Message{ID: "th--compaction-1", Message: api.UIMessage{ID: "compaction-1", Role: "assistant"}}
	ind.Metadata.Extra = map[string]json.RawMessage{"isCompactionIndicator": raw(true), "liveTurnMessageId": raw("th--r1")}
	user := api.Message{ID: "th--u1", Message: api.UIMessage{ID: "u1", Role: "user"}}
	msgs := []api.Message{user, reply, ind}

	if got := cpInlineFor(msgs, 1); got == nil || got.ID != ind.ID {
		t.Fatalf("reply's indicator = %v", got)
	}
	if !cpInlined(msgs, 2) {
		t.Fatal("indicator row still draws at the bottom")
	}
	a := &App{}
	d := a.msgDerive(&msgs[1], false)
	split := false
	for _, g := range d.groups {
		if g.start == 3 {
			split = true
		}
	}
	if !split {
		t.Fatalf("the rail is not split at the kept tail: %+v", d.groups)
	}

	// A later user message ends the turn: an indicator past it is not the reply's.
	far := []api.Message{user, reply, {ID: "th--u2", Message: api.UIMessage{ID: "u2", Role: "user"}}, ind}
	if cpInlineFor(far, 1) != nil || cpInlined(far, 3) {
		t.Fatal("indicator matched across a turn")
	}
	// The compaction kept the whole reply: the server stores no
	// compactedPartsBefore, and the pill opens the reply instead of a row
	// under it (Discord: tangcuyu, 0.4.1412).
	whole := reply
	whole.Metadata.Extra = nil
	msgs = []api.Message{user, whole, ind}
	if got := cpInlineFor(msgs, 1); got == nil || got.ID != ind.ID || !cpInlined(msgs, 2) {
		t.Fatal("a compaction that kept the whole reply still draws under it")
	}
	if cpCut(&msgs[1]) != 0 {
		t.Fatalf("whole reply cut = %d", cpCut(&msgs[1]))
	}
	// An indicator naming a reply that is not there keeps its own row.
	gone := ind
	gone.Metadata.Extra = map[string]json.RawMessage{"isCompactionIndicator": raw(true), "liveTurnMessageId": raw("th--nope")}
	if cpInlined([]api.Message{user, whole, gone}, 2) {
		t.Fatal("an indicator without its reply moved")
	}
	// A pre-request compaction (no liveTurnMessageId) stays where it is.
	pre := ind
	pre.Metadata.Extra = map[string]json.RawMessage{"isCompactionIndicator": raw(true)}
	if cpInlined([]api.Message{user, pre, reply}, 1) {
		t.Fatal("a pre-request indicator moved")
	}
}
