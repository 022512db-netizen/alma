package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func rawMeta(t *testing.T, v map[string]any) api.Meta {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal meta: %v", err)
	}
	var m api.Meta
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal meta: %v", err)
	}
	return m
}

func makeMsg(t *testing.T, id string, parts []api.Part, meta map[string]any) api.Message {
	t.Helper()
	var mm api.Meta
	if meta != nil {
		mm = rawMeta(t, meta)
	}
	return api.Message{
		ID:       id,
		ThreadID: "t1",
		Message:  api.UIMessage{ID: id, Role: "assistant", Parts: parts},
		Metadata: mm,
	}
}

func TestApplySnapshotWritesBackProtectedLiveTailAndTerminalTool(t *testing.T) {
	a := New()
	ts := a.state("t1")
	initial := makeMsg(t, "m1", []api.Part{
		{Type: "tool-Bash", ToolCallID: "c1", State: "input-available"},
	}, map[string]any{"slotId": "slot-1", "streamEpoch": "e1", "streamSeq": 1})
	a.setMessages(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{initial}}, "seed")

	acc := api.NewAccumulator(initial)
	acc.Apply([]api.Delta{
		{Type: "tool_output_streaming", PartIndex: 0, ToolCallID: "c1", Stream: &api.StreamOutput{Stdout: "live-stdout\n"}},
		{Type: "tool_output_set", Seq: 2, PartIndex: 0, ToolCallID: "c1", State: "output-available", Output: json.RawMessage(`"ok"`), StreamEpoch: "e1"},
	})
	ts.accs["m1"] = acc
	a.writeLive(ts, acc.Msg)

	// Simulate a fetch initiated strictly after the live write that returned a
	// lagging snapshot (tool still running, no streamingOutput).
	requestedAt := nowMs() + 50
	stale := makeMsg(t, "m1", []api.Part{
		{Type: "tool-Bash", ToolCallID: "c1", State: "input-available"},
	}, map[string]any{"streamEpoch": "e1", "streamSeq": 1})
	a.applySnapshot(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{stale}}, requestedAt)

	got := ts.data.Messages[0].Message.Parts[0]
	if got.State != "output-available" {
		t.Fatalf("part state = %q, want output-available (must not regress on refetch)", got.State)
	}
	if got.Stream == nil || got.Stream.Stdout != "live-stdout\n" {
		t.Fatalf("part stream = %+v, want live-stdout tail preserved immediately", got.Stream)
	}
	if ts.data.Messages[0].Metadata.SlotID != "slot-1" {
		t.Fatalf("slotId = %q, want slot-1 preserved", ts.data.Messages[0].Metadata.SlotID)
	}
}

func TestApplySnapshotClearsGapFromRawWatermarkedSnapshotAndReplaysTail(t *testing.T) {
	a := New()
	ts := a.state("t1")
	initial := makeMsg(t, "m1", []api.Part{
		{Type: "text", Text: "A", State: "streaming"},
	}, map[string]any{"streamEpoch": "e1", "streamSeq": 1})
	a.setMessages(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{initial}}, "seed")

	// seq 2 and 3 are lost; seq 4 arrives while the fetch is in flight (which
	// bumps liveWriteTime past requestedAt).
	requestedAt := nowMs()
	time.Sleep(2 * time.Millisecond)
	a.onDeltas("t1", "m1", []api.Delta{
		{Type: "text_append", Seq: 4, PartIndex: 0, Text: "D", StreamEpoch: "e1"},
	})
	if !ts.accs["m1"].HasGap() {
		t.Fatal("expected gap before snapshot")
	}

	serverSnap := makeMsg(t, "m1", []api.Part{
		{Type: "text", Text: "ABC", State: "streaming"},
	}, map[string]any{"streamEpoch": "e1", "streamSeq": 3})
	a.applySnapshot(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{serverSnap}}, requestedAt)

	if ts.accs["m1"].HasGap() {
		t.Fatal("expected gap cleared after watermarked snapshot")
	}
	if got := ts.data.Messages[0].Message.Parts[0].Text; got != "ABCD" {
		t.Fatalf("text = %q, want ABCD (snapshot seq 3 + buffered pending seq 4)", got)
	}
}

func TestApplySnapshotAdoptsEarlyDeltasWhenMessageAddedWasLost(t *testing.T) {
	a := New()
	ts := a.state("t1")
	a.setMessages(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}}, "seed")

	// Bound check: flooding early deltas stays capped at MaxPendingDeltas.
	flood := make([]api.Delta, api.MaxPendingDeltas+10)
	for i := range flood {
		flood[i] = api.Delta{Type: "text_append", Seq: int64(i + 3), PartIndex: 0, Text: "x", StreamEpoch: "e1"}
	}
	a.onDeltas("t1", "m-flood", flood)
	if got := len(ts.early["m-flood"]); got != api.MaxPendingDeltas {
		t.Fatalf("len(early) = %d, want cap %d", got, api.MaxPendingDeltas)
	}

	a.onDeltas("t1", "m2", []api.Delta{
		{Type: "text_append", Seq: 2, PartIndex: 0, Text: "old", StreamEpoch: "e2"},
		{Type: "text_append", Seq: 3, PartIndex: 0, Text: "!", StreamEpoch: "e2"},
	})
	snap := makeMsg(t, "m2", []api.Part{
		{Type: "text", Text: "hello", State: "streaming"},
	}, map[string]any{"streamEpoch": "e2", "streamSeq": 2})
	a.applySnapshot(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{snap}}, nowMs()+10)

	if len(ts.early["m2"]) != 0 {
		t.Fatal("expected early deltas cleared after adoption")
	}
	if got := ts.data.Messages[0].Message.Parts[0].Text; got != "hello!" {
		t.Fatalf("text = %q, want hello!", got)
	}
}

func TestTurnFinishedAndGenerationErrorFinalizeStreamingParts(t *testing.T) {
	for _, mode := range []string{"thread_generating_false", "generation_error"} {
		t.Run(mode, func(t *testing.T) {
			a := New()
			ts := a.state("t1")
			m := makeMsg(t, "m1", []api.Part{
				{Type: "text", Text: "partial", State: "streaming"},
			}, map[string]any{"streamEpoch": "e1", "streamSeq": 1})
			a.setMessages(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{m}}, "seed")
			ts.accs["m1"] = api.NewAccumulator(m)
			ts.early["orphan"] = []api.Delta{{Type: "text_append", Seq: 1, Text: "z"}}
			a.generating["t1"] = true

			switch mode {
			case "thread_generating_false":
				a.handleEvent(api.Event{Type: "thread_generating", Data: json.RawMessage(`{"id":"t1","isGenerating":false}`)})
			case "generation_error":
				a.handleEvent(api.Event{Type: "generation_error", Data: json.RawMessage(`{"threadId":"t1","message":"boom"}`)})
			}

			if got := ts.data.Messages[0].Message.Parts[0].State; got != "done" {
				t.Fatalf("part state = %q, want done", got)
			}
			if len(ts.accs) != 0 || len(ts.early) != 0 {
				t.Fatalf("expected accs and early cleared, got accs=%d early=%d", len(ts.accs), len(ts.early))
			}
		})
	}
}

// A reply whose last deltas sit behind a missing one is read again when the
// turn ends: the resync timer is gone with its accumulator by then.
func TestTurnFinishedWithADeltaGapReadsTheThreadAgain(t *testing.T) {
	for _, gap := range []bool{false, true} {
		a := New()
		ts := a.state("t1") // not the open thread: a re-read is ts.stale
		m := makeMsg(t, "m1", []api.Part{
			{Type: "text", Text: "A", State: "streaming"},
		}, map[string]any{"streamEpoch": "e1", "streamSeq": 1})
		a.setMessages(ts, &api.ThreadWithMessages{Thread: api.Thread{ID: "t1"}, Messages: []api.Message{m}}, "seed")
		a.generating["t1"] = true
		seq := int64(2)
		if gap {
			seq = 3
		}
		a.onDeltas("t1", "m1", []api.Delta{
			{Type: "text_append", Seq: seq, PartIndex: 0, Text: "C", StreamEpoch: "e1"},
		})
		a.handleEvent(api.Event{Type: "thread_generating", Data: json.RawMessage(`{"id":"t1","isGenerating":false}`)})
		if ts.stale != gap {
			t.Fatalf("gap=%v: thread read again = %v", gap, ts.stale)
		}
	}
}
