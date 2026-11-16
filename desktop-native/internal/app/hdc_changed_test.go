package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestHdcChanges(t *testing.T) {
	var h hdcChanges
	h.add(&herdr.ToolCall{Name: "Edit", Input: map[string]any{"file_path": "/r/a.go", "old_string": "a\nb", "new_string": "a\nc\nd"}})
	h.add(&herdr.ToolCall{Name: "Write", Input: map[string]any{"file_path": "/r/b.go", "content": "1\n2\n3\n"}})
	h.add(&herdr.ToolCall{Name: "Edit", IsError: true, Input: map[string]any{"file_path": "/r/c.go", "old_string": "a", "new_string": "b"}})
	h.add(&herdr.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}})
	h.add(&herdr.ToolCall{Name: "apply_patch", Input: map[string]any{"input": "*** Begin Patch\n*** Update File: x/y.ts\n@@\n-old\n+new\n+more\n*** Add File: z.md\n+hi\n*** End Patch"}})
	h.add(&herdr.ToolCall{Name: "Edit", Input: map[string]any{"file_path": "/r/a.go", "old_string": "d", "new_string": ""}})
	want := []hdcChangedFile{{"/r/a.go", 2, 2, 2}, {"/r/b.go", 3, 0, 0}, {"x/y.ts", 2, 1, 0}, {"z.md", 1, 0, 0}}
	if len(h.files) != len(want) {
		t.Fatalf("files %+v", h.files)
	}
	for i, w := range want {
		if h.files[i] != w {
			t.Errorf("file %d = %+v, want %+v", i, h.files[i], w)
		}
	}
	if got := hdcRelPath("/r/x/a.go", "/r"); got != "x/a.go" {
		t.Errorf("rel %q", got)
	}
	if got := hdcRelPath("/q/a.go", "/r"); got != "/q/a.go" {
		t.Errorf("rel outside %q", got)
	}
}

func TestHdcTurnTarget(t *testing.T) {
	// The view's top at 100 on screen, scrolled to 500; turns at 50, 300, 700 on screen.
	ys := []float32{50, 300, 700}
	if to, end, ok := hdcTurnTarget(ys, 100, 500, 10, -1); !ok || end || to != 440 {
		t.Errorf("up = %v %v %v; want 440", to, end, ok)
	}
	if to, end, ok := hdcTurnTarget(ys, 100, 500, 10, 1); !ok || end || to != 690 {
		t.Errorf("down = %v %v %v; want 690", to, end, ok)
	}
	if _, end, ok := hdcTurnTarget(ys[:1], 100, 500, 10, 1); !ok || !end {
		t.Errorf("down past the last should go to the end")
	}
	if to, _, ok := hdcTurnTarget(nil, 100, 500, 10, -1); !ok || to != 0 {
		t.Errorf("up with no turn above should go to the top")
	}
	if _, _, ok := hdcTurnTarget(nil, 100, 0, 10, -1); ok {
		t.Errorf("up at the top should do nothing")
	}
}
