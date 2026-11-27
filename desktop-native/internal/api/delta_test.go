package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func asst(id string, parts ...Part) Message {
	return Message{ID: id, ThreadID: "t", Message: UIMessage{ID: id, Role: "assistant", Parts: parts}}
}

func TestAccumulatorSeqOrderingAndGaps(t *testing.T) {
	a := NewAccumulator(asst("m", Part{Type: "text"}))
	a.Apply([]Delta{{Type: "text_append", Seq: 1, PartIndex: 0, Text: "a"}})
	// seq 3 arrives before 2: held as pending.
	a.Apply([]Delta{{Type: "text_append", Seq: 3, PartIndex: 0, Text: "c"}})
	if got := a.Msg.Message.Parts[0].Text; got != "a" {
		t.Fatalf("gap applied early: %q", got)
	}
	a.Apply([]Delta{{Type: "text_append", Seq: 2, PartIndex: 0, Text: "b"}})
	if got := a.Msg.Message.Parts[0].Text; got != "abc" {
		t.Fatalf("pending not drained: %q", got)
	}
	// duplicates are skipped
	if a.Apply([]Delta{{Type: "text_append", Seq: 2, PartIndex: 0, Text: "b"}}) {
		t.Fatal("duplicate reported a change")
	}
	if a.LastSeq != 3 {
		t.Fatalf("lastSeq %d", a.LastSeq)
	}
	// out-of-order inside one batch is sorted
	a.Apply([]Delta{{Type: "text_append", Seq: 5, PartIndex: 0, Text: "e"}, {Type: "text_append", Seq: 4, PartIndex: 0, Text: "d"}})
	if got := a.Msg.Message.Parts[0].Text; got != "abcde" {
		t.Fatalf("batch order: %q", got)
	}
}

func TestAccumulatorToolLifecycle(t *testing.T) {
	a := NewAccumulator(asst("m"))
	var p Part
	_ = json.Unmarshal([]byte(`{"type":"tool-bash","toolCallId":"c1","state":"input-streaming","input":{}}`), &p)
	// output streams in before the part exists: buffered.
	a.Apply([]Delta{{Type: "tool_output_streaming", PartIndex: -1, ToolCallID: "c1", Stream: &StreamOutput{Stdout: "early "}}})
	a.Apply([]Delta{{Type: "part_add", Seq: 1, Part: &p}})
	a.Apply([]Delta{{Type: "tool_input_append", Seq: 2, PartIndex: 0, InputKey: "command", Text: "ls "}})
	a.Apply([]Delta{{Type: "tool_input_append", Seq: 3, PartIndex: 0, InputKey: "command", Text: "-la"}})
	a.Apply([]Delta{{Type: "tool_output_streaming", PartIndex: -1, ToolCallID: "c1", Stream: &StreamOutput{Stdout: "late"}}})
	a.Apply([]Delta{{Type: "tool_output_set", Seq: 4, PartIndex: 0, State: "output-available", Output: json.RawMessage(`"ok"`)}})
	got := a.Msg.Message.Parts[0]
	var in map[string]string
	_ = json.Unmarshal(got.Input, &in)
	if in["command"] != "ls -la" {
		t.Fatalf("input %v", in)
	}
	if got.Stream == nil || got.Stream.Stdout != "early late" {
		t.Fatalf("stream %+v", got.Stream)
	}
	if got.State != "output-available" || string(got.Output) != `"ok"` {
		t.Fatalf("output %s %s", got.State, got.Output)
	}
	// part_update by toolCallId
	a.Apply([]Delta{{Type: "part_update", Seq: 5, PartIndex: -1, ToolCallID: "c1", Updates: map[string]json.RawMessage{"state": json.RawMessage(`"output-error"`)}}})
	if a.Msg.Message.Parts[0].State != "output-error" {
		t.Fatal("part_update by toolCallId")
	}
	// the stream keeps through a JSON round trip
	b, _ := json.Marshal(a.Msg.Message.Parts[0])
	if !strings.Contains(string(b), `"streamingOutput"`) {
		t.Fatalf("lost streamingOutput: %s", b)
	}
}

func TestStreamTailCap(t *testing.T) {
	s := appendTail(strings.Repeat("x", MaxStreamTail), "yz")
	if len([]rune(s)) != MaxStreamTail || !strings.HasSuffix(s, "yz") {
		t.Fatalf("tail len %d", len([]rune(s)))
	}
}

func TestMergeSnapshotKeepsLiveAhead(t *testing.T) {
	a := NewAccumulator(asst("m", Part{Type: "text"}))
	a.Apply([]Delta{{Type: "text_append", Seq: 1, PartIndex: 0, Text: "hello world"}})
	// a stale server copy (shorter text) must not roll the stream back
	a.MergeSnapshot(asst("m", Part{Type: "text", Text: "hello"}))
	if a.Msg.Message.Parts[0].Text != "hello world" {
		t.Fatalf("rolled back: %q", a.Msg.Message.Parts[0].Text)
	}
	// a longer authoritative copy replaces
	a.MergeSnapshot(asst("m", Part{Type: "text", Text: "hello world!!"}, Part{Type: "text", Text: "x"}))
	if len(a.Msg.Message.Parts) != 2 || a.Msg.Message.Parts[0].Text != "hello world!!" {
		t.Fatalf("not replaced: %+v", a.Msg.Message.Parts)
	}
	if a.LastSeq != 1 {
		t.Fatal("lastSeq must survive a snapshot")
	}
}

func TestMetadataUpdate(t *testing.T) {
	a := NewAccumulator(asst("m"))
	d := 2
	a.Msg.Metadata.Depth = &d
	a.Apply([]Delta{{Type: "metadata_update", Seq: 1, Metadata: map[string]json.RawMessage{"usage": json.RawMessage(`{"in":1}`)}}})
	if a.Msg.Metadata.Depth == nil || *a.Msg.Metadata.Depth != 2 {
		t.Fatal("metadata_update lost typed fields")
	}
	if _, ok := a.Msg.Metadata.Extra["usage"]; !ok {
		t.Fatal("metadata_update did not merge")
	}
}

// Discord (tangcuyu): a message_updated carrying the database copy, written a
// beat behind the stream, put finished Read rows back on "Reading".
func TestMergeSnapshotNeverRunsAFinishedToolAgain(t *testing.T) {
	part := func(state string) Part {
		var p Part
		if err := json.Unmarshal([]byte(`{"type":"tool-Read","toolCallId":"c1","state":"`+state+`","input":{"file_path":"a.rs"}}`), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := NewAccumulator(asst("m", Part{Type: "text"}, part("input-available")))
	a.Apply([]Delta{{Type: "text_append", Seq: 1, PartIndex: 0, Text: "hi"}})
	a.Apply([]Delta{{Type: "tool_output_set", Seq: 2, PartIndex: 1, State: "output-available", Output: json.RawMessage(`"ok"`)}})
	a.MergeSnapshot(asst("m", Part{Type: "text", Text: "hi"}, part("input-available")))
	if got := a.Msg.Message.Parts[1].State; got != "output-available" {
		t.Fatalf("ahead merge regressed: %q", got)
	}
	a.MergeSnapshot(asst("m", Part{Type: "text", Text: "hi there"}, part("input-available")))
	if got := a.Msg.Message.Parts[1]; got.State != "output-available" || string(got.Output) != `"ok"` {
		t.Fatalf("replace regressed: %q %s", got.State, got.Output)
	}
	a.MergeSnapshot(asst("m", Part{Type: "text", Text: "hi there"}, part("output-error")))
	if got := a.Msg.Message.Parts[1].State; got != "output-error" {
		t.Fatalf("a terminal snapshot state is taken: %q", got)
	}
}
