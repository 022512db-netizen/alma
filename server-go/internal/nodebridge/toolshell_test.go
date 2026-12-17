package nodebridge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// G7 step 4: the shell's wire bytes (go-turn-bridge.ts goToolShellRequestFromWire).
func TestTurnToolShellBytes(t *testing.T) {
	var raws []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		raws = append(raws, r.URL.Path+" "+string(raw))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/__alma_go/turn/shell/close" {
			_, _ = w.Write([]byte(`{"closed":true}`))
			return
		}
		if r.URL.Path == "/__alma_go/turn/shell/steer" {
			_, _ = w.Write([]byte(`{"active":true,"promoted":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"output":{"ok":1}}`))
	}))
	defer srv.Close()
	c := New(func() string { return strings.TrimPrefix(srv.URL, "http://") }, "s")
	ctx := context.Background()
	sh := &TurnToolShell{ThreadID: "t1", Model: "p:m", MessageStorageID: "t1--g", Tools: []string{"Echo"}}
	if _, err := c.TurnTool(ctx, TurnToolRequest{TurnID: "g1", ToolCallID: "c", ToolName: "Echo", Shell: sh}); err != nil {
		t.Fatal(err)
	}
	if sh.EffectiveSkillIDs != nil {
		t.Fatal("the caller's shell was changed")
	}
	ws, vis := "/w", false
	full := &TurnToolShell{ThreadID: "t1", Model: "p:m", ToolKeys: []string{"Read"}, EffectiveSkillIDs: []string{"s"}, SkillRequiredTools: []string{"Bash"},
		EffectiveToolKeys: []string{"Read"}, ActiveTools: []string{}, WorkspacePath: &ws, Source: "telegram", MessageStorageID: "t1--g", UserMessageID: "u", VisionInput: &vis}
	if _, err := c.TurnTool(ctx, TurnToolRequest{TurnID: "g1", ToolCallID: "c", ToolName: "Echo", Input: json.RawMessage(`{"a":1}`), Shell: full}); err != nil {
		t.Fatal(err)
	}
	active, promoted, err := c.TurnShellSteer(ctx, "g1", "c")
	if err != nil || !active || promoted != 1 {
		t.Fatalf("steer: active=%v promoted=%d err=%v", active, promoted, err)
	}
	closed, err := c.TurnShellClose(ctx, "g1", true)
	if err != nil || !closed {
		t.Fatalf("close: %v %v", closed, err)
	}
	want := []string{
		`/__alma_go/turn/tool {"turnId":"g1","toolCallId":"c","toolName":"Echo","input":{},"shell":{"threadId":"t1","model":"p:m","effectiveSkillIds":[],"skillRequiredTools":[],"effectiveToolKeys":[],"activeTools":null,"workspacePath":null,"workspaceHostId":null,"messageStorageId":"t1--g","tools":["Echo"]}}`,
		`/__alma_go/turn/tool {"turnId":"g1","toolCallId":"c","toolName":"Echo","input":{"a":1},"shell":{"threadId":"t1","model":"p:m","toolKeys":["Read"],"effectiveSkillIds":["s"],"skillRequiredTools":["Bash"],"effectiveToolKeys":["Read"],"activeTools":[],"workspacePath":"/w","workspaceHostId":null,"source":"telegram","messageStorageId":"t1--g","userMessageId":"u","visionInput":false}}`,
		`/__alma_go/turn/shell/steer {"turnId":"g1","toolCallId":"c"}`,
		`/__alma_go/turn/shell/close {"turnId":"g1","aborted":true}`,
	}
	for i := range want {
		if i >= len(raws) || strings.TrimSpace(raws[i]) != want[i] {
			t.Fatalf("call %d:\n got %v\nwant %s", i, raws, want[i])
		}
	}
}
