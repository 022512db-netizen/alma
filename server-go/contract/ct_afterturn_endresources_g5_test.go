//go:build contract

package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G5c-2: finalizeTurn's end resources — Node's own run in node mode and
// with the kill switch; Go's (server-go/internal/afterturn/endresources.go)
// after the finish for a Go turn. The golden keeps the tool-model request
// (whole body), the message_updated metadata and the stored list: an
// existing file is kept once with its trimmed description, a missing one
// and a duplicate are dropped.

func isEndResourcesReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("You are an artifact extractor.")) && bytes.Contains(r.Body, []byte(tag))
	}
}

var g5cWorkspaceLine = regexp.MustCompile(`(Workspace root \(use to resolve relative paths\): )[^"\\]*`)

func TestCtAfterTurnEndResourcesG5(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	// No memories: a turn here would otherwise save one that later tests
	// (TestCtTurnAnalyses) retrieve, and earlier tests' memories would
	// reach this request.
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"enabled": false}})
	ws := wsDial(t, "/ws/threads")

	tag := uniq("ct-g5r")
	dir := t.TempDir()
	file := filepath.Join(dir, "report-"+tag+".md")
	if err := os.WriteFile(file, []byte("# report\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + tag})["id"])
	reply, _ := json.Marshal(map[string]any{"resources": []any{
		map[string]any{"path": "  " + file + "  ", "description": "  The report  ", "title": " "},
		map[string]any{"path": filepath.Join(dir, "missing-"+tag+".md")},
		map[string]any{"path": file, "description": "again"},
		"not an object",
	}})
	// The rules answer during this test only: a later test's system prompt
	// can carry this one's text (memories).
	var live atomic.Bool
	live.Store(true)
	t.Cleanup(func() { live.Store(false) })
	llm.On(func(r *mockllm.Request) bool { return live.Load() && isEndResourcesReq(tag)(r) }, mockllm.Reply{Text: "Result:\n" + string(reply)})
	llm.On(func(r *mockllm.Request) bool {
		return live.Load() && bytes.Contains(r.Body, []byte(tag)) && !isEndResourcesReq(tag)(r) && !isSuggestionsReq(tag)(r) && !isTitleReq(tag)(r)
	}, mockllm.Reply{Text: "I wrote the report to " + file + " for " + tag + ". It is ready."})
	from := b25LogLen(t)
	mark := ws.mark()
	titleTurn(t, c, ws, model, tid, "write the report "+tag)

	var frame map[string]any
	ws.waitFor(mark, 30*time.Second, "message_updated with endResources", func(m map[string]any) bool {
		if m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "endResources") != nil {
			frame = m
			return true
		}
		return false
	})
	mid := str(dig(frame, "data", "id"))
	norm := func(s string) string {
		s = strings.ReplaceAll(s, dir, "<dir>")
		s = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s, tag, "TAG"), tid, "TID"), mid, "MID")
		s = g5cWorkspaceLine.ReplaceAllString(s, "$1<ws>")
		return g5cSlot.ReplaceAllString(turnFinalizeNorm(b22TS.ReplaceAllString(s, "<ts>")), `"slotId":"<slot>"`)
	}
	var lines []string
	var reqs []mockllm.Request
	for _, r := range llm.Requests() {
		if isEndResourcesReq(tag)(&r) {
			reqs = append(reqs, r)
		}
	}
	lines = append(lines, "requests: "+itoa(len(reqs)))
	for _, r := range reqs {
		lines = append(lines, "request: "+r.Method+" "+r.Path+" "+norm(string(r.Body)))
	}
	b, _ := json.Marshal(g5cMeta(dig(frame, "data", "metadata")))
	lines = append(lines, "message_updated: "+norm(string(b)))
	var stored sql.NullString
	if err := db.QueryRow(`SELECT json_extract(metadata, '$.endResources') FROM chat_messages WHERE id = ?`, mid).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	lines = append(lines, "stored: "+norm(stored.String))
	if b24HasLog(t) {
		needle := "suggestions, endResources, skill run in Go"
		want := 0
		if g5cAfterTurnInGo() {
			want = 1
		}
		if k := b27Count(t, from, "[turn-finish] thread "+tid+": ", needle); k != want {
			t.Errorf("%d end-resource run(s) in Go, want %d", k, want)
		}
		if k := b27Count(t, from, "endResources to Node ("); k != 0 {
			t.Errorf("%d end-resource run(s) fell back to Node", k)
		}
		if k := b27Count(t, from, "written by Node"); k != 0 {
			t.Errorf("%d write(s) fell back to Node", k)
		}
		if k := b27Count(t, from, "[EndResources] Stored 1 resource(s) for message "+mid); k != 1 {
			t.Errorf("%d stored log line(s), want 1", k)
		}
	}
	goldenCompare(t, "afterturn-endresources-g5.golden.txt", lines)
}
