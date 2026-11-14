//go:build contract

package contract

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestCtThreadsB49 reads a thread's context usage (GET
// /api/threads/:threadId/context-usage, B49): the compaction view (dead
// rows, a summary and its re-run, a partial row's live tail, a summary-less
// indicator), the notes and sent-at lines on user rows, every part kind the
// estimator reads, the stored overhead and wire ratio, and stored usage —
// both provider conventions, stale before an indicator, live for the turn
// the indicator names. Node, Go, go-proxy and TURNS share one golden.
func TestCtThreadsB49(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	var lines []string
	t.Cleanup(func() {
		ctExec(t, db, `DELETE FROM chat_messages WHERE thread_id IN ('ct-b49-t', 'ct-b49-e')`)
		ctExec(t, db, `DELETE FROM chat_threads WHERE id IN ('ct-b49-t', 'ct-b49-e')`)
	})
	const tid = "ct-b49-t"
	base := "/api/threads/" + tid + "/context-usage"
	get := func(name, target string) {
		// Twice: a first read Node repairs (the chronology) is Go's on the second.
		for _, label := range []string{name, name + " again"} {
			r := c.get(target)
			lines = append(lines, label+" "+itoa(r.Status)+" "+string(r.Body))
		}
	}

	ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES ('ct-b49-e', 'B49 empty', '{"activePath":[],"_activePathRebuilt":true}', '2026-03-01T00:00:00.000Z', '2026-03-01T00:00:00.000Z')`)
	big := strings.Repeat("QUJD", 1500)
	rows := []struct{ id, msg, meta string }{
		{"ct-b49-c1", `{"id":"ct-b49-c1","role":"user","parts":[{"type":"text","text":"old ask"}]}`, `{"isCompacted":true}`},
		{"ct-b49-c2", `{"id":"ct-b49-c2","role":"assistant","parts":[{"type":"text","text":"old answer"}]}`, `{"isCompacted":true}`},
		{"ct-b49-i1", `{"id":"ct-b49-i1","role":"assistant","parts":[{"type":"text","text":"🗜️ **Context Compacted**"}]}`,
			`{"isCompactionIndicator":true,"compactionSummary":"Earlier: the user asked about X.","compactedMessageIds":["ct-b49-c1","ct-b49-c2"]}`},
		{"ct-b49-i2", `{"id":"ct-b49-i2","role":"assistant","parts":[{"type":"text","text":"🗜️ **Context Compacted**"}]}`,
			`{"isCompactionIndicator":true,"compactionSummary":"Earlier (re-run): the user asked about X, twice.","compactedMessageIds":["ct-b49-c1"]}`},
		{"ct-b49-u1", `{"id":"ct-b49-u1","role":"user","parts":[{"type":"text","text":"ct context 你好世界 ` + strings.Repeat("token ", 50) + `"}]}`,
			`{"sentAtTimeZone":"Asia/Kolkata","replyTo":{"messageId":"ct-b49-c1","role":"user","excerpt":"old ask"},"personalDispatch":"run-1"}`},
		{"ct-b49-a1", `{"id":"ct-b49-a1","role":"assistant","parts":[` +
			`{"type":"tool-Read","toolCallId":"gone","input":{"file_path":"/gone"},"output":"compacted away"},` +
			`{"type":"reasoning","text":"thinking it over"},{"type":"text","text":"an answer"},` +
			`{"type":"tool-Read","toolCallId":"r1","input":{"file_path":"/x","n":[1,2.5,true,null]},"output":{"image_base64":"` + big + `","note":"n"}},` +
			`{"type":"dynamic-tool","toolName":"probe","toolCallId":"d1","rawInput":"raw input","errorText":"boom"},` +
			`{"type":"file","mediaType":"text/plain","data":"abcdefghij"},` +
			`{"type":"source-url","source":{"url":"https://example.invalid/s"}},{"type":"step-start"}]}`,
			`{"compactedPartsBefore":1}`},
		{"ct-b49-u2", `{"id":"ct-b49-u2","role":"user","parts":[{"type":"text","text":"next 次の質問"}]}`, `{"personalBusy":true,"sentAtTimeZone":"UTC"}`},
		{"ct-b49-a2", `{"id":"ct-b49-a2","role":"assistant","parts":[{"type":"text","text":"done"}]}`, ``},
	}
	var path []string
	for _, r := range rows {
		path = append(path, r.id)
	}
	pj, _ := json.Marshal(path)
	ctExec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, 'B49', ?, '2026-03-01T00:00:00.000Z', '2026-03-01T00:00:00.000Z')`,
		tid, `{"activePath":`+string(pj)+`,"_activePathRebuilt":true}`)
	parent := any(nil)
	for i, r := range rows {
		at := time.Date(2026, 3, 1, 10, 0, i, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
		var meta any
		if r.meta != "" {
			meta = r.meta
		}
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES (?, ?, ?, 0, ?, ?, ?, ?, ?)`,
			r.id, tid, parent, r.msg, meta, at, at, at)
		parent = r.id
	}

	// route: GET /api/threads/:threadId/context-usage
	get("no model", base)
	get("missing", "/api/threads/ct-b49-none/context-usage?model="+esc(model))
	get("empty", "/api/threads/ct-b49-e/context-usage?model=nocolon")
	get("bad model", base+"?model=nocolon")
	get("estimate", base+"?model="+esc(model))

	ctExec(t, db, `UPDATE chat_threads SET metadata = json_set(metadata, '$.fixedOverheadTokens', 500, '$.wireTokenRatio', 1.37) WHERE id = ?`, tid)
	get("overhead", base+"?model="+esc(model))

	usage := func(u string) {
		ctExec(t, db, `UPDATE chat_messages SET metadata = ? WHERE id = 'ct-b49-a2'`, `{"usage":`+u+`}`)
	}
	usage(`{"inputTokens":1200,"outputTokens":300,"cachedInputTokens":5000}`)
	get("usage disjoint", base+"?model="+esc(model))
	usage(`{"inputTokens":6000,"cachedInputTokens":5000}`)
	get("usage inclusive", base+"?model="+esc(model))
	usage(`{"inputTokens":0,"outputTokens":7}`)
	get("usage zero", base+"?model="+esc(model))
	usage(`{"inputTokens":4321,"outputTokens":7}`)

	// An indicator after the turn: its usage is stale unless the indicator
	// names it as the live turn.
	at := "2026-03-01T10:00:30.000Z"
	ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES ('ct-b49-i3', ?, 'ct-b49-a2', 0, ?, '{"isCompactionIndicator":true}', ?, ?, ?)`,
		tid, `{"id":"ct-b49-i3","role":"assistant","parts":[{"type":"text","text":"🗜️ **Context Compacted**"}]}`, at, at, at)
	ctExec(t, db, `UPDATE chat_threads SET metadata = json_insert(metadata, '$.activePath[#]', 'ct-b49-i3') WHERE id = ?`, tid)
	get("stale usage", base+"?model="+esc(model))
	ctExec(t, db, `UPDATE chat_messages SET metadata = '{"isCompactionIndicator":true,"liveTurnMessageId":"ct-b49-a2"}' WHERE id = 'ct-b49-i3'`)
	get("live turn", base+"?model="+esc(model))

	if ctServer() == "go" && b24HasLog(t) {
		needle := "[threads-b49] context usage of ct-b49-t in Go"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	goldenCompare(t, "threads_b49.golden", lines)
}
