package acp

import (
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/ai/provider"
)

type sliceEmitter struct {
	parts []provider.StreamPart
}

func (e *sliceEmitter) enqueue(p provider.StreamPart) { e.parts = append(e.parts, p) }
func (e *sliceEmitter) close()                        {}

func TestInitialTerminalToolCallEmitsResultOnce(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    string
		wantError bool
	}{
		{name: "completed", status: "completed", wantError: false},
		{name: "failed", status: "failed", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var st streamState
			st.reset()
			em := &sliceEmitter{}
			notif := jsjson.Obj("sessionId", "s1", "update", jsjson.Obj(
				"sessionUpdate", "tool_call",
				"toolCallId", "c1",
				"title", "Read source file",
				"status", tc.status,
				"rawInput", jsjson.Obj("path", "example.ts"),
				"content", []any{jsjson.Obj("type", "content", "content", jsjson.Obj("type", "text", "text", "example result"))},
			))
			if err := st.handle(em, notif); err != nil {
				t.Fatalf("handle: %v", err)
			}
			var starts, calls, results int
			var gotErr bool
			var gotResult any
			for _, p := range em.parts {
				switch p.Type {
				case provider.StreamToolInputStart:
					starts++
				case provider.StreamToolCall:
					calls++
				case provider.StreamToolResult:
					results++
					gotErr = p.IsError != nil && *p.IsError
					gotResult = p.Result
				}
			}
			if starts != 1 || calls != 1 || results != 1 {
				t.Fatalf("parts counts start=%d call=%d result=%d, want 1/1/1 (parts=%+v)", starts, calls, results, em.parts)
			}
			if gotErr != tc.wantError {
				t.Fatalf("IsError = %v, want %v", gotErr, tc.wantError)
			}
			if gotResult == nil {
				t.Fatal("expected non-nil tool result")
			}
		})
	}
}
