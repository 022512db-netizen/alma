//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B8: the thread read routes the Go server answers from SQLite alone
// (internal/threadshttp/b8.go): goal/loop from thread metadata, the
// file-change log and diff stats (with their cache), execution traces and
// the trace tree. The bodies are compared byte for byte where they are
// deterministic; every assertion holds against Node as well.

func TestCtThreadsB8GoalLoopFromMetadata(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	base := "/api/threads/" + esc(tid)
	cases := []struct {
		meta       map[string]any
		goal, loop string
	}{
		{map[string]any{"goal": map[string]any{"condition": "c", "achievedAt": 0.0, "x": []any{1.0}}, "loop": map[string]any{"prompt": "p", "stoppedAt": "t"}},
			`{"goal":{"achievedAt":0,"condition":"c","x":[1]},"active":true}`, `{"loop":{"prompt":"p","stoppedAt":"t"},"active":false}`},
		{map[string]any{"goal": map[string]any{"condition": 5.0, "achievedAt": "x"}, "loop": "p"},
			`{"goal":null,"active":false}`, `{"loop":null,"active":false}`},
		{map[string]any{"goal": map[string]any{"condition": "", "achievedAt": "2026"}, "loop": map[string]any{"prompt": ""}},
			`{"goal":{"achievedAt":"2026","condition":""},"active":false}`, `{"loop":{"prompt":""},"active":true}`},
		{map[string]any{"goal": []any{"condition"}, "loop": nil},
			`{"goal":null,"active":false}`, `{"loop":null,"active":false}`},
	}
	// (The client sends sorted keys; the stored order is echoed back.)
	for i, tc := range cases {
		c.put(base, map[string]any{"metadata": tc.meta}).Want(200)
		// route: GET /api/threads/:id/goal
		if got := string(c.get(base + "/goal").Want(200).Body); got != tc.goal {
			t.Errorf("case %d goal = %s, want %s", i, got, tc.goal)
		}
		// route: GET /api/threads/:id/loop
		if got := string(c.get(base + "/loop").Want(200).Body); got != tc.loop {
			t.Errorf("case %d loop = %s, want %s", i, got, tc.loop)
		}
	}
	if got := string(c.get("/api/threads/ct-no-such-thread/loop").Want(200).Body); got != `{"loop":null,"active":false}` {
		t.Errorf("unknown thread loop = %s", got)
	}
}

// b8Changes returns the file-writes list with each item's raw bytes.
func b8Changes(t *testing.T, c *ctClient, tid string) ([]json.RawMessage, []map[string]any) {
	t.Helper()
	var body struct {
		FileWrites []json.RawMessage `json:"fileWrites"`
	}
	r := c.get("/api/threads/" + esc(tid) + "/file-writes").Want(200)
	if err := json.Unmarshal(r.Body, &body); err != nil || !reflect.DeepEqual(thKeys(t, r.Body, -1), []string{"fileWrites"}) {
		t.Fatalf("file-writes body %.300s", r.Body)
	}
	var parsed []map[string]any
	for _, raw := range body.FileWrites {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		parsed = append(parsed, m)
	}
	return body.FileWrites, parsed
}

func TestCtThreadsB8FileWritesAndDiffStats(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	base := "/api/threads/" + esc(tid)
	tool := func(typ, state, callID string, input map[string]any, extra ...any) map[string]any {
		p := map[string]any{"type": typ, "state": state, "input": input}
		if callID != "" {
			p["toolCallId"] = callID
		}
		for i := 0; i+1 < len(extra); i += 2 {
			p[extra[i].(string)] = extra[i+1]
		}
		return p
	}
	mid := t2Inject(t, c, tid, "assistant",
		// input-available counts for the log (not for diff stats); a null
		// bytes_written falls back to the UTF-8 length.
		tool("tool-Write", "input-available", "ct-w1", map[string]any{"file_path": "/ct/x", "content": "a$b"}, "output", map[string]any{"bytes_written": nil}),
		// No toolCallId: the key is left out. $& $` $' are replace patterns.
		tool("tool-Edit", "done", "", map[string]any{"file_path": "/ct/x", "old_string": "a", "new_string": "[$&$`$']"}),
		// replace_all over "" splits into code units.
		tool("tool-Edit", "output-available", "ct-e2", map[string]any{"file_path": "/ct/x", "old_string": "", "new_string": "-", "replace_all": true}),
		tool("tool-Write", "done", "ct-w2", map[string]any{"file_path": "/ct/x", "content": "é"}),
		tool("tool-Write", "input-streaming", "ct-w3", map[string]any{"file_path": "/ct/x", "content": "partial"}),
		tool("tool-Edit", "done", "ct-e3", map[string]any{"file_path": "/ct/y", "old_string": "zz", "new_string": "y", "replace_all": nil}),
		"text", 3.0, []any{"tool-Edit"},
	)
	raws, parsed := b8Changes(t, c, tid)
	if len(raws) != 5 {
		t.Fatalf("file-writes: %d items: %v", len(raws), parsed)
	}
	ts := str(parsed[0]["timestamp"])
	tail := fmt.Sprintf(`"messageId":%q,"timestamp":%q`, mid, ts)
	want := []string{
		`{"type":"write","filePath":"/ct/x","content":"a$b","bytesWritten":3,"toolCallId":"ct-w1",` + tail + `}`,
		`{"type":"edit","filePath":"/ct/x","oldString":"a","newString":"[$&$` + "`" + `$']","replaceAll":false,` + tail + `}`,
		`{"type":"edit","filePath":"/ct/x","oldString":"","newString":"-","replaceAll":true,"toolCallId":"ct-e2",` + tail + `}`,
		`{"type":"write","filePath":"/ct/x","content":"é","bytesWritten":2,"toolCallId":"ct-w2",` + tail + `,"previousContent":"[-a-$-b-]-$-b"}`,
		`{"type":"edit","filePath":"/ct/y","oldString":"zz","newString":"y","replaceAll":false,"toolCallId":"ct-e3",` + tail + `}`,
	}
	for i := range want {
		if string(raws[i]) != want[i] {
			t.Errorf("change %d =\n%s\nwant\n%s", i, raws[i], want[i])
		}
	}

	// route: GET /api/threads/:threadId/diff-stats
	// Edits before /ct/x is written whole: "a"→"[…]" +1 -1, ""→"-" +1; then
	// Write "é" +1 (its final content); "zz"→"y" +1 -1.
	if got := string(c.get(base + "/diff-stats").Want(200).Body); got != `{"additions":4,"deletions":2,"filesChanged":2}` {
		t.Fatalf("diff-stats = %s", got)
	}
	if got := string(c.get(base + "/diff-stats").Want(200).Body); got != `{"additions":4,"deletions":2,"filesChanged":2}` {
		t.Fatalf("cached diff-stats = %s", got)
	}
	// A later write counts once the thread's updatedAt moves.
	t2Inject(t, c, tid, "assistant", tool("tool-Write", "done", "ct-w4", map[string]any{"file_path": "/ct/z", "content": "1\n2"}))
	time.Sleep(5 * time.Millisecond)
	c.put(base, map[string]any{"title": uniq("ct b8 bump")}).Want(200)
	if got := string(c.get(base + "/diff-stats").Want(200).Body); got != `{"additions":6,"deletions":2,"filesChanged":3}` {
		t.Fatalf("diff-stats after bump = %s", got)
	}
	if _, parsed := b8Changes(t, c, tid); len(parsed) != 6 || parsed[5]["toolCallId"] != "ct-w4" {
		t.Fatalf("file-writes after second message: %v", parsed)
	}

	// A non-string content is Node's TypeError (Buffer.byteLength,
	// String.prototype.split): 500 from both routes.
	bad := str(ctThread(t, c, nil)["id"])
	t2Inject(t, c, bad, "assistant", tool("tool-Write", "done", "ct-w5", map[string]any{"file_path": "/ct/n", "content": 5.0}))
	// route: GET /api/threads/:threadId/file-writes
	c.get("/api/threads/" + esc(bad) + "/file-writes").Want(500)
	c.get("/api/threads/" + esc(bad) + "/diff-stats").Want(500)
}

var ctOpKeys = []string{"id", "messageId", "threadId", "surface", "model", "providerId", "status", "turnEndReason", "turnEndReasonNormalized",
	"turnEndReasonSource", "stepCount", "inputTokens", "outputTokens", "cachedInputTokens", "cacheWriteInputTokens", "reasoningTokens",
	"totalTokens", "contextTokens", "durationMs", "errorName", "errorMessage", "providerResponseId", "metadata", "startedAt", "endedAt",
	"createdAt", "updatedAt"}

var ctStepKeys = []string{"id", "opId", "messageId", "threadId", "seq", "stepNumber", "stepType", "rawFinishReason", "finishReason",
	"inputTokens", "outputTokens", "cachedInputTokens", "cacheWriteInputTokens", "reasoningTokens", "totalTokens", "toolCallCount",
	"toolNames", "textPreview", "warnings", "providerResponseId", "durationMs", "metadata", "createdAt"}

func TestCtThreadsB8Traces(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	ws := wsDial(t, "/ws/threads")
	llm.On(tfStream("ct-b8-trace-1"), mockllm.Reply{Text: "first  \n traced\treply"})
	llm.On(tfStream("ct-b8-trace-2"), mockllm.Reply{Text: "second"})
	_, a1, _ := tfTurn(t, ws, tid, model, "ct-b8-trace-1")
	_, a2, _ := tfTurn(t, ws, tid, model, "ct-b8-trace-2")
	base := "/api/threads/" + esc(tid) + "/traces"

	// route: GET /api/threads/:threadId/traces
	ids := func(q string) []string {
		var body struct {
			Traces []json.RawMessage `json:"traces"`
		}
		r := c.get(base + q).Want(200)
		if err := json.Unmarshal(r.Body, &body); err != nil {
			t.Fatalf("traces%s: %.300s", q, r.Body)
		}
		var out []string
		for _, raw := range body.Traces {
			if k := thKeys(t, raw, -1); !reflect.DeepEqual(k, ctOpKeys) {
				t.Fatalf("trace keys %v", k)
			}
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			out = append(out, str(m["messageId"]))
		}
		return out
	}
	eventually(t, 10*time.Second, "both traces", func() bool { return len(ids("")) == 2 })
	newestFirst := []string{a2, a1}
	for q, want := range map[string][]string{
		"": newestFirst, "?limit=1": {a2}, "?limit=0": newestFirst, "?limit=abc": newestFirst,
		"?limit=-1": newestFirst, "?limit=9999": newestFirst, "?limit=": newestFirst, "?other=1": newestFirst,
	} {
		if got := ids(q); !reflect.DeepEqual(got, want) {
			t.Errorf("traces%s = %v, want %v", q, got, want)
		}
	}
	if got := ids("?limit=1.5"); len(got) != 0 {
		t.Errorf("traces?limit=1.5 = %v, want [] (SQLite rejects a REAL LIMIT; Node swallows it)", got)
	}
	if got := string(c.get("/api/threads/ct-no-such-thread/traces").Want(200).Body); got != `{"traces":[]}` {
		t.Errorf("unknown thread traces = %s", got)
	}

	// route: GET /api/messages/:messageId/trace
	r := c.get("/api/messages/" + esc(a1) + "/trace").Want(200)
	if k := thKeys(t, r.Body, -1); !reflect.DeepEqual(k, []string{"op", "steps"}) {
		t.Fatalf("trace keys %v", k)
	}
	var tr struct {
		Op    json.RawMessage   `json:"op"`
		Steps []json.RawMessage `json:"steps"`
	}
	_ = json.Unmarshal(r.Body, &tr)
	if !reflect.DeepEqual(thKeys(t, tr.Op, -1), ctOpKeys) || len(tr.Steps) == 0 || !reflect.DeepEqual(thKeys(t, tr.Steps[0], -1), ctStepKeys) {
		t.Fatalf("trace body %.800s", r.Body)
	}
	var op map[string]any
	_ = json.Unmarshal(tr.Op, &op)
	// By op id too, and the same body.
	if r2 := c.get("/api/messages/" + esc(str(op["id"])) + "/trace").Want(200); string(r2.Body) != string(r.Body) {
		t.Fatalf("by op id:\n%s\nvs\n%s", r2.Body, r.Body)
	}
	wantErr(t, c.get("/api/messages/ct-no-such-message/trace"), 404, "No trace for message")

	tree := c.get("/api/messages/" + esc(a1) + "/trace?format=tree").Want(200)
	if ct := tree.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("tree content-type %q", ct)
	}
	lines := strings.Split(string(tree.Body), "\n")
	num := `(\d+|\d+\.\dk)`
	pats := []string{
		`^Agent Operation ` + regexp.QuoteMeta(str(op["id"])+" "+model) + ` 1 steps \d+\.\ds \[completed\]$`,
		`^└─ Step \d+ \[\S+\] \d+\.\ds$`,
		`^   ├─ LLM in:` + num + ` out:` + num + ` tokens( cache:\d+%)?$`,
		`^   └─ Output first traced reply( \(\S+\))?$`,
		`^   done turnEndReason=stop \(\S+\) tokens=` + num + ` ctx=` + num + `$`,
	}
	if len(lines) != len(pats) {
		t.Fatalf("tree has %d lines:\n%s", len(lines), tree.Body)
	}
	for i, p := range pats {
		if !regexp.MustCompile(p).MatchString(lines[i]) {
			t.Errorf("tree line %d %q !~ %s", i, lines[i], p)
		}
	}
	none := c.get("/api/messages/ct-no-such-message/trace?format=tree").Want(200)
	if string(none.Body) != "(no trace for ct-no-such-message)" {
		t.Fatalf("tree for none: %q", none.Body)
	}
}

func TestCtThreadsB8HarnessMissing(t *testing.T) {
	c := newClient(t)
	tid := str(ctThread(t, c, nil)["id"])
	// route: GET /api/threads/:threadId/missions/:missionId/harness
	r := c.get("/api/threads/" + esc(tid) + "/missions/ct-no-such-mission/harness").Want(404)
	if string(r.Body) != `{"error":"Mission not found"}` {
		t.Fatalf("harness 404 body %s", r.Body)
	}
}
