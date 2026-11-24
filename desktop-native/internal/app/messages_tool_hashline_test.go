package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestMsgToolEditCard (Discord, tangcuyu): an Edit call's card shows what
// it changed. The hashline Edit ({path, edits}) has no old text to diff:
// it drew an empty card under "Edited …", and a click on the row, open
// from the start, changed nothing. It now names its file and shows its
// arguments and result, as Electron does; the text-replace Edit keeps
// its diff.
func TestMsgToolEditCard(t *testing.T) {
	raw := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	cases := []struct {
		name, row string
		part      api.Part
		want      []string
	}{
		{"replace", "Edited proj/src/main.go", api.Part{Type: "tool-Edit", ToolCallID: "e1", State: "output-available",
			Input:  raw(map[string]any{"file_path": "/home/u/proj/src/main.go", "old_string": "alpha line\n", "new_string": "omega line\n"}),
			Output: raw(map[string]any{"file_path": "/home/u/proj/src/main.go", "replacements": 1, "changed": true, "start_line": 3})},
			[]string{"alpha line", "omega line"}},
		{"hashline", "Edited proj/src/main.go", api.Part{Type: "tool-Edit", ToolCallID: "e2", State: "output-available",
			Input:  raw(map[string]any{"path": "/home/u/proj/src/main.go", "edits": []any{map[string]any{"op": "replace", "pos": "3#AB", "lines": []string{"omega line"}}}}),
			Output: raw(map[string]any{"result": "Applied 1 edit(s) to src/main.go (net +0 lines)", "changed": true, "firstChangedLine": 3})},
			[]string{"omega line", "Applied 1 edit(s)"}},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			a := New()
			a.threadsReady, a.connected, a.sb.wsAsked = true, true, true
			now := time.Now().UTC().Format(time.RFC3339)
			th := api.Thread{ID: "t1", Title: "Edit", CreatedAt: now, UpdatedAt: now}
			a.threads = []api.Thread{th}
			d0, d1 := 0, 1
			s := &api.ThreadWithMessages{Thread: th}
			for _, m := range []api.Message{
				{ID: "u", ThreadID: "t1", Message: api.UIMessage{ID: "u", Role: "user", Parts: []api.Part{{Type: "text", Text: "edit it"}}}, Metadata: api.Meta{Depth: &d0}},
				{ID: "a", ThreadID: "t1", Message: api.UIMessage{ID: "a", Role: "assistant", Parts: []api.Part{
					{Type: "text", State: "done", Text: "Editing."}, cs.part}}, Metadata: api.Meta{Depth: &d1}},
			} {
				b, _ := json.Marshal(m)
				var d api.Message
				_ = json.Unmarshal(b, &d)
				s.Messages = append(s.Messages, d)
			}
			tt := ui.NewTester(a.View, 1280, 800)
			a.openThread("t1")
			a.setMessages(a.state("t1"), s, "fetch")
			tt.Frame()
			tt.Advance(time.Second)
			if !tt.HasText(cs.row) {
				_ = tt.Click("Expand activity")
				tt.Advance(time.Second)
			}
			if !tt.HasText(cs.row) {
				t.Fatalf("no row %q: %q", cs.row, tt.Texts())
			}
			for _, w := range cs.want {
				if !tt.HasText(w) {
					t.Errorf("open card lacks %q: %q", w, tt.Texts())
				}
			}
			// A click closes the open row: its body goes.
			if err := tt.Click(cs.row); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if tt.HasText(cs.want[0]) {
				t.Errorf("row did not close on click: %q", strings.Join(tt.Texts(), " | "))
			}
		})
	}
}
