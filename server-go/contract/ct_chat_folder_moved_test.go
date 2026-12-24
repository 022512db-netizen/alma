//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// The chat folder moved to another drive (postmortem 479): the older chats
// follow it, whether it was moved before the setting changed or after, and
// a turn never makes the old folder again. Go's (the Go server's setting
// write and turn start do it).
func TestCtChatFolderMoved(t *testing.T) {
	if os.Getenv("ALMA_CT_SERVER") != "go" {
		t.Skip("go mode only")
	}
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	base := ctTempDir(t)
	first, second, third := filepath.Join(base, "first"), filepath.Join(base, "second"), filepath.Join(base, "third")
	setRoot := func(dir string) map[string]any {
		return map[string]any{"general": map[string]any{"sessionWorkspaceRoot": dir}}
	}
	ctPatchSettingsUndo(t, c, setRoot(first))

	sock := wsDial(t, "/ws/threads")
	sock.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
	say := func(tid, tag string) {
		t.Helper()
		text := uniq(tag)
		llm.On(mockllm.MatchUserText(text), mockllm.Reply{Text: "ok"})
		evs := turnEvents(t, sock, generate(t, sock, tid, model, text), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: %v", tag, evTypes(evs))
		}
	}
	pathOf := func(wid string) string {
		for _, w := range c.get("/api/workspaces?includeHiddenTemporary=true").Want(200).Arr() {
			if dig(w, "id") == wid {
				return str(dig(w, "path"))
			}
		}
		return ""
	}
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	say(tid, "chat-folder one")
	wid := str(c.get("/api/threads/" + esc(tid)).Want(200).Obj()["workspaceId"])
	at := pathOf(wid)
	rel, err := filepath.Rel(first, at)
	if err != nil || !filepath.IsLocal(rel) {
		t.Fatalf("the chat's folder is %q, not under %q", at, first)
	}
	ctWriteFile(t, at, "outputs/report.md", "report")

	// Moved, then set: the chat follows on the setting's write.
	if err := os.Rename(first, second); err != nil {
		t.Fatal(err)
	}
	mark := sock.mark()
	c.put("/api/settings", setRoot(second)).Want(200)
	sock.waitFor(mark, 10*time.Second, "workspace_updated", func(e map[string]any) bool {
		return e["type"] == "workspace_updated" && dig(e, "data", "path") == filepath.Join(second, rel)
	})
	if got := pathOf(wid); got != filepath.Join(second, rel) {
		t.Fatalf("moved, then set: the chat is at %q", got)
	}

	// Set, then moved: it follows with its next turn.
	c.put("/api/settings", setRoot(third)).Want(200)
	time.Sleep(300 * time.Millisecond)
	if got := pathOf(wid); got != filepath.Join(second, rel) {
		t.Fatalf("set, nothing moved yet: the chat is at %q", got)
	}
	if err := os.Rename(second, third); err != nil {
		t.Fatal(err)
	}
	say(tid, "chat-folder two")
	if got := pathOf(wid); got != filepath.Join(third, rel) {
		t.Fatalf("set, then moved: the chat is at %q", got)
	}
	for _, old := range []string{first, second} {
		if _, err := os.Stat(old); err == nil {
			t.Errorf("%s is back", old)
		}
	}
	if b, err := os.ReadFile(filepath.Join(third, rel, "outputs", "report.md")); err != nil || string(b) != "report" {
		t.Errorf("the chat's file: %q %v", b, err)
	}
}
