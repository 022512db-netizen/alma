package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUX34IsOpenSide(t *testing.T) {
	prev := ux34Sides
	ux34Sides = map[string]*ux34Side{
		"side-1": {Parent: "main-1", Base: 2},
		"side-2": {Parent: "main-1", Base: 2},
	}
	t.Cleanup(func() { ux34Sides = prev })

	a := New()
	a.current = "main-1"
	if a.ux34IsOpenSide("side-1") {
		t.Fatal("expected false before dock is opened")
	}
	s := a.artSFor(false)
	s.open = true
	s.tab = artTabSideChat
	a.ux34SetActiveSide("main-1", "side-1")

	if !a.ux34IsOpenSide("side-1") {
		t.Fatal("expected active side-1 to be reported open")
	}
	if a.ux34IsOpenSide("side-2") {
		t.Fatal("expected sibling side-2 not to be reported open")
	}
	if a.ux34IsOpenSide("main-1") {
		t.Fatal("expected parent thread not to be reported as open side")
	}

	s.tab = artTabFiles
	if a.ux34IsOpenSide("side-1") {
		t.Fatal("expected false when dock is on another tab")
	}
	s.tab = artTabSideChat
	s.open = false
	if a.ux34IsOpenSide("side-1") {
		t.Fatal("expected false when dock is closed")
	}
	s.open = true
	a.cv.page = "settings"
	if a.ux34IsOpenSide("side-1") {
		t.Fatal("expected false when another page is shown")
	}
}

func TestComposerQueuesWhileCompacting(t *testing.T) {
	a := New()
	a.client = api.NewClient("http://127.0.0.1:1")
	a.socket = &api.Socket{}
	a.post = func(func()) {} // the failed write puts the row back: not here
	a.cmpInit()
	a.current = "t1"
	a.defaultModel = "p:m"
	a.draftModel = "p:m"
	a.settingsTree = map[string]any{"chat": map[string]any{"followUpBehavior": "steer"}}

	a.handleEvent(api.Event{Type: "context_compaction_started", Data: json.RawMessage(`{"threadId":"t1"}`)})
	if !a.cmpCompacting("t1") {
		t.Fatal("expected cmpCompacting=true after context_compaction_started")
	}
	if !a.cmpSubmit("t1", "queued during compact") {
		t.Fatal("cmpSubmit returned false while compacting")
	}
	if got := len(a.cmp.queue["t1"]); got != 1 || a.cmp.queue["t1"][0].content != "queued during compact" {
		t.Fatalf("queue = %+v, want 1 queued message", a.cmp.queue["t1"])
	}
	// Send Now must not drop/flush while compaction is still active.
	a.cmpSendNow("t1")
	if got := len(a.cmp.queue["t1"]); got != 1 {
		t.Fatalf("cmpSendNow flushed during compaction: len=%d", got)
	}

	a.handleEvent(api.Event{Type: "context_compacted", Data: json.RawMessage(`{"threadId":"t1","success":true,"compactedMessageCount":7}`)})
	if a.cmpCompacting("t1") {
		t.Fatal("expected cmpCompacting=false after context_compacted")
	}
	// Once compacting clears, cmpSendNow flushes immediately.
	a.cmpSendNow("t1")
	if got := len(a.cmp.queue["t1"]); got != 0 {
		t.Fatalf("expected queue flushed after compaction cleared, len=%d", got)
	}
}

func TestFileRefUsesCurrentThreadWorkspaceOverStaleDock(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()
	outDir := filepath.Join(newDir, "outputs")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(outDir, "report_2026-12-17.xlsx")
	if err := os.WriteFile(target, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := New()
	oldWS := "ws-old"
	a.threads = []api.Thread{
		{ID: "t-old", WorkspaceID: &oldWS},
		{ID: "t-new"},
	}
	// Dock is still bound to t-old.
	s := a.artSFor(false)
	s.threadID = "t-old"
	s.wsID = "ws-old"
	s.wsPath = oldDir

	// User switches to t-new; backend lazily provisions session workspace ws-new.
	a.current = "t-new"
	payload, _ := json.Marshal(map[string]any{
		"id":            "t-new",
		"workspaceId":   "ws-new",
		"workspacePath": newDir,
	})
	a.handleEvent(api.Event{Type: "thread_workspace_set", Data: payload})

	got := a.tsFileRefAbs("outputs/report_2026-12-17.xlsx")
	if got != target {
		t.Fatalf("tsFileRefAbs = %q, want %q", got, target)
	}
	abs, dirs := a.tsLeadFileRef(s, "outputs/report_2026-12-17.xlsx")
	if abs != target {
		t.Fatalf("tsLeadFileRef = %q (dirs=%v), want %q", abs, dirs, target)
	}
}
