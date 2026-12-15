package raftbridge

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// raft-bridge.test.ts and raft-status.test.ts, in Go.

func TestG284UserText(t *testing.T) {
	if got := userText([]*message{{target: "dm:@joe", senderType: "human", senderName: "joe", content: "hi"}}); got != "hi" {
		t.Fatalf("dm %q", got)
	}
	got := userText([]*message{
		{target: "#general", senderType: "human", senderName: "joe", content: "@alma help"},
		{target: "#general", senderType: "human", senderName: "ann", attachments: []string{"log.txt"}},
		{target: "#general", senderType: "human", senderName: "bob", content: "   "},
	})
	if got != "@joe: @alma help\n\n@ann: [attachment: log.txt]" {
		t.Fatalf("channel %q", got)
	}
}

func TestG284AnswerText(t *testing.T) {
	p := func(kv ...any) any { return obj(kv...) }
	for _, c := range []struct {
		parts []any
		want  string
	}{
		{[]any{p("type", "text", "text", "Done.")}, "Done."},
		{[]any{p("type", "text", "text", "Working"), p("type", "tool-AttemptCompletion", "output", p("result", "All set"))}, "Working\nAll set"},
		{[]any{p("type", "text", "text", "All  set"), p("type", "tool-AttemptCompletion", "output", p("result", "All set"))}, "All  set"},
		{[]any{p("type", "tool-AttemptCompletion", "output", p("result", "Only result"))}, "Only result"},
		{[]any{
			p("type", "text", "text", "Subagent text", "parentToolCallId", "tc_1"),
			p("type", "tool-AttemptCompletion", "parentToolCallId", "tc_1", "output", p("result", "Subagent done")),
			p("type", "text", "text", "Main answer."),
		}, "Main answer."},
	} {
		if got := answerText(c.parts); got != c.want {
			t.Errorf("%s: %q, want %q", jsonx.MarshalString(c.parts), got, c.want)
		}
	}
}

func TestG284StatusEvent(t *testing.T) {
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	a := statusEvent(report{status: "working", detail: "Running\n Bash", hook: "PreToolUse", tool: "Bash"}, now, "1")
	b := statusEvent(report{status: "working"}, now, "2")
	if a.Val("schema") != "raft-activity.v1" || a.Val("occurredAt") != "2026-12-05T10:00:00.000Z" || a.Val("detail") != "Running Bash" || a.Val("hookEventName") != "PreToolUse" || a.Val("toolName") != "Bash" {
		t.Fatalf("event %s", jsonx.MarshalString(a))
	}
	if a.Val("eventId") == b.Val("eventId") {
		t.Fatal("same eventId")
	}
	if _, has := b.Get("detail"); has {
		t.Fatal("empty detail kept")
	}
	if d := statusEvent(report{status: "error", detail: strings.Repeat("x", 500)}, now, "3").Val("detail").(string); len([]rune(d)) != 200 {
		t.Fatalf("detail %d", len([]rune(d)))
	}
}

func TestG284ToolName(t *testing.T) {
	p := func(kv ...any) any { return obj(kv...) }
	for _, c := range []struct {
		part any
		want string
	}{
		{p("type", "tool-Bash"), "Bash"},
		{p("type", "tool-invocation", "toolInvocation", p("toolName", "Read")), "Read"},
		{p("type", "dynamic-tool", "toolName", "mcp__x"), "mcp__x"},
		{p("type", "text"), ""},
		{p("type", "reasoning"), ""},
		{nil, ""},
	} {
		if got := toolName(c.part); got != c.want {
			t.Errorf("%v: %q", c.part, got)
		}
	}
}

func TestG284FormatTarget(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`{"channel_type":"channel","channel_name":"general"}`, "#general"},
		{`{"channel_type":"dm","channel_name":"joe"}`, "dm:@joe"},
		{`{"channel_type":"thread","channel_name":"thread-1a2b","parent_channel_name":"general"}`, "#general:1a2b"},
		{`{"channel_type":"thread","channel_name":"thread-9","parent_channel_name":"joe","parent_channel_type":"dm","task_conversation_number":3}`, "dm:@joe:#3"},
	} {
		v, _ := jsonx.Parse([]byte(c.in))
		o, _ := jsonx.AsObject(v)
		if got := formatTarget(o); got != c.want {
			t.Errorf("%s: %q, want %q", c.in, got, c.want)
		}
	}
}
