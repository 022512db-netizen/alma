package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestMsgSubStoppedRunSettles: a subagent stopped mid-stream never sends
// its completed frame (Discord: iuengei). Once the reply ends, a run the
// server no longer holds live stops streaming; a background run it still
// holds keeps streaming.
func TestMsgSubStoppedRunSettles(t *testing.T) {
	a := &App{}
	ev := func(typ, key string) {
		b, _ := json.Marshal(map[string]any{
			"context": map[string]any{"taskId": "task-" + key, "threadId": "th1", "parentMessageId": "m1", "parentToolCallId": "call-" + key, "subagentMessageId": key},
			"message": map[string]any{"id": key, "role": "assistant", "parts": []any{map[string]any{"type": "text", "text": "working on", "state": "streaming"}}},
		})
		a.msgSubOnEvent(typ, b)
	}
	ev("subagent_message_added", "subagent-stopped-1")
	ev("subagent_message_added", "subagent-bg-2")
	s := a.msgTools()
	if !s.subs["subagent-stopped-1"].streaming || !s.subs["subagent-bg-2"].streaming {
		t.Fatal("runs not streaming")
	}
	msgSubSettleLive(s, "th1", []api.MsgLiveSubagent{{Context: api.MsgSubagentContext{SubagentMessageID: "subagent-bg-2"}}})
	stopped := s.subs["subagent-stopped-1"]
	if stopped.streaming {
		t.Error("the stopped run still streams")
	}
	if st := stopped.acc.Msg.Message.Parts[0].State; st != "done" {
		t.Errorf("its text part = %q", st)
	}
	if !s.subs["subagent-bg-2"].streaming {
		t.Error("the live background run stopped streaming")
	}
	if runs := a.msgTaskRuns("call-subagent-stopped-1", ""); len(runs) != 1 || runs[0].taskID != "task-subagent-stopped-1" {
		t.Errorf("runs = %+v", runs)
	}
}
