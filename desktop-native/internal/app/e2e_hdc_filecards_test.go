//go:build e2e

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestE2EHdcFileCards: a reply that hands over a file shows it as a card
// under the reply.
func TestE2EHdcFileCards(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "sponsor-deck", "Magpie 赞助合作方案 2026（11 月版）.pdf")
	os.MkdirAll(filepath.Dir(pdf), 0o755)
	os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644)
	hdcE2EFixture = func(fx *hdcFixture) {
		ts := time.Now().UTC().Format(time.RFC3339)
		items := []any{
			map[string]any{"id": "u1", "kind": "user", "text": "把你更新后的PDF发过来。", "time": ts},
			map[string]any{"id": "a1", "kind": "assistant", "time": ts,
				"text": "更新后的 PDF 已经导出，并在 Finder 里选中了：\n\n`" + pdf + "`\n\n以后发给赞助方就用这一份。"},
		}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, true)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "the reply", func() bool { return tt.HasText("以后发给赞助方就用这一份。") })
	e.until(t, "the file card", func() bool { return tt.HasText("Document · PDF") })
	shot(t, tt, "hdc-filecard")
}

// TestE2EHdcSentFile: a file the agent sent with `alma send file` shows as
// a card under its steps, and the reply naming it adds no second one.
func TestE2EHdcSentFile(t *testing.T) {
	dir := t.TempDir()
	pdf := filepath.Join(dir, "Magpie 赞助合作方案 2026（11 月版）.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644)
	hdcE2EFixture = func(fx *hdcFixture) {
		ts := time.Now().UTC().Format(time.RFC3339)
		items := []any{
			map[string]any{"id": "u1", "kind": "user", "text": "把你更新后的PDF发过来。", "time": ts},
			map[string]any{"id": "t1", "kind": "tool", "time": ts, "tool": map[string]any{
				"id": "t1", "name": "Bash", "summary": "alma send file", "done": true,
				"result": "✅ Sent it", "input": map[string]any{"command": `alma send file "` + pdf + `" "更新后的版本"`}}},
			map[string]any{"id": "a1", "kind": "assistant", "time": ts, "text": "发过去了：`" + pdf + "`"},
		}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, true)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "the reply", func() bool { return tt.HasText("发过去了：") })
	e.until(t, "the file card", func() bool { return tt.HasText("Document · PDF") })
	if n := len(tt.FindAll("Document · PDF")); n != 1 {
		t.Fatalf("%d cards, want 1", n)
	}
	shot(t, tt, "hdc-sentfile")
}

// TestE2EHdcSentWidget: a page the agent sent with `alma send widget` is
// drawn in the chat under its steps, titled, as a widgetRenderer call is
// in Alma's own chat, not shown as a file card.
func TestE2EHdcSentWidget(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "downloads.html")
	os.WriteFile(page, []byte(`<style>.n{font:600 28px var(--font-sans);color:var(--foreground)}</style><div class="n" id="n">0</div><button onclick="n.textContent=+n.textContent+1">Add one</button>`), 0o644)
	hdcE2EFixture = func(fx *hdcFixture) {
		ts := time.Now().UTC().Format(time.RFC3339)
		items := []any{
			map[string]any{"id": "u1", "kind": "user", "text": "画个计数器给我看看。", "time": ts},
			map[string]any{"id": "t1", "kind": "tool", "time": ts, "tool": map[string]any{
				"id": "t1", "name": "Bash", "summary": "alma send widget", "done": true,
				"result": "✅ Sent it", "input": map[string]any{"command": `alma send widget "` + page + `" "Counter"`}}},
			map[string]any{"id": "a1", "kind": "assistant", "time": ts, "text": "计数器在上面，点按钮加一。"},
		}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, true)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "the reply", func() bool { return tt.HasText("计数器在上面，点按钮加一。") })
	e.until(t, "the widget's title", func() bool { return tt.HasText("Counter") })
	if tt.HasText("downloads.html") {
		t.Fatal("the widget shows as a file card")
	}
	var w *bpgWidget
	for k, x := range e.a.bpg().widgets {
		if strings.HasPrefix(k, "hdc-widget:") {
			w = x
		}
	}
	if w == nil || !strings.HasPrefix(w.thread, "hdc:") || w.prompt == nil || !strings.Contains(w.html, "Add one") {
		t.Fatalf("the widget: %+v", w)
	}
	shot(t, tt, "hdc-sentwidget")
}
