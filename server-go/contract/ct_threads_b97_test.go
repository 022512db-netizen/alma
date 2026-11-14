//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	b97ISO  = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`)
	b97Port = regexp.MustCompile(`localhost:\d+`)
)

// TestThreadsB97Golden records the exact bodies (key order included) of the
// routes B97 moved to Go, normalized for ids, paths, ports and times, in a
// Node-recorded golden.
func TestThreadsB97Golden(t *testing.T) {
	c := newClient(t)
	if tok := dig(c.get("/api/settings").Want(200).JSON(), "telegram", "botToken"); tok != nil && tok != "" {
		t.Skip("a Telegram bot token is configured: a valid voice send would reach Telegram")
	}
	tid := str(ctThread(t, c, nil)["id"])
	png := t2TempFile(t, "ct-pixel.png", t2PNG)
	doc := t2TempFile(t, "ct-report.txt", []byte("ct document"))
	var subs [][2]string
	sub := func(from, to string) { subs = append(subs, [2]string{from, to}) }
	sub(tid, "<tid>")
	sub(filepath.Dir(png), "<pngdir>")
	sub(filepath.Dir(doc), "<docdir>")
	norm := func(b []byte) string {
		var buf bytes.Buffer
		if json.Compact(&buf, b) == nil {
			b = buf.Bytes()
		}
		s := string(b)
		// Latest first: a message id "<tid>--x" goes before the thread id.
		for i := len(subs) - 1; i >= 0; i-- {
			s = strings.ReplaceAll(s, subs[i][0], subs[i][1])
		}
		s = b97ISO.ReplaceAllString(s, "<iso>")
		return b97Port.ReplaceAllString(s, "localhost:<port>")
	}
	var lines []string
	call := func(label, method, path string, body any) *ctResp {
		r := c.do(method, path, body)
		lines = append(lines, fmt.Sprintf("%s %d %s", label, r.Status, norm(r.Body)))
		return r
	}
	// row records the stored message and metadata of message id mid.
	row := func(label, mid string) {
		r := c.get("/api/threads/" + esc(tid) + "/messages").Want(200)
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal(r.Body, &rows); err != nil {
			t.Fatal(err)
		}
		for _, m := range rows {
			var id string
			_ = json.Unmarshal(m["id"], &id)
			if id == mid {
				lines = append(lines, fmt.Sprintf("%s message=%s metadata=%s", label, norm(m["message"]), norm(m["metadata"])))
				return
			}
		}
		t.Fatalf("%s: message %s not stored", label, mid)
	}
	mid := func(r *ctResp, key string) {
		id := str(r.Obj()[key])
		if id == "" {
			t.Fatalf("no %s in %s", key, r.Body)
		}
		n := len(subs)
		if _, inner, ok := strings.Cut(id, "--"); ok {
			sub(inner, fmt.Sprintf("<row%d>", n))
		}
		sub(id, fmt.Sprintf("<mid%d>", n))
	}
	base := "/api/threads/" + esc(tid)

	// route: POST /api/threads/:threadId/inject-test-message
	r := call("inject", "POST", base+"/inject-test-message", map[string]any{"role": "user", "parts": []any{t2Text("ct b97")}})
	mid(r, "messageId")
	lines[len(lines)-1] = "inject " + norm(r.Body)
	row("inject row", str(r.Obj()["messageId"]))
	r = call("inject default", "POST", base+"/inject-test-message", map[string]any{})
	mid(r, "messageId")
	lines[len(lines)-1] = "inject default " + norm(r.Body)
	row("inject default row", str(r.Obj()["messageId"]))

	// route: POST /api/threads/:threadId/send-document
	call("doc none", "POST", base+"/send-document", map[string]any{})
	call("doc relative", "POST", base+"/send-document", map[string]any{"filePath": "ct-report.txt"})
	call("doc caption type", "POST", base+"/send-document", map[string]any{"filePath": doc, "caption": 5})
	call("doc caption long", "POST", base+"/send-document", map[string]any{"filePath": doc, "caption": strings.Repeat("c", 2001)})
	call("doc empty id", "POST", base+"/send-document", map[string]any{"filePath": doc, "messageId": ""})
	call("doc no thread", "POST", "/api/threads/ct-no-such-thread/send-document", map[string]any{"filePath": doc})
	call("doc missing", "POST", base+"/send-document", map[string]any{"filePath": doc + ".missing"})
	call("doc dir", "POST", base+"/send-document", map[string]any{"filePath": filepath.Dir(doc)})
	call("doc stale", "POST", base+"/send-document", map[string]any{"filePath": doc, "messageId": "ct-stale"})
	r = c.post(base+"/send-document", map[string]any{"filePath": doc, "caption": " ct caption "}).Want(200)
	mid(r, "messageId")
	lines = append(lines, "doc ok "+norm(r.Body))
	row("doc row", str(r.Obj()["messageId"]))

	// route: POST /api/threads/:threadId/send-photo
	call("photo none", "POST", base+"/send-photo", map[string]any{})
	call("photo no thread", "POST", "/api/threads/ct-no-such-thread/send-photo", map[string]any{"filePath": png})
	call("photo missing", "POST", base+"/send-photo", map[string]any{"filePath": png + ".missing.png"})
	call("photo dir", "POST", base+"/send-photo", map[string]any{"filePath": filepath.Dir(png)})
	call("photo type", "POST", base+"/send-photo", map[string]any{"filePath": doc})
	r = c.post(base+"/send-photo", map[string]any{"filePath": png, "caption": " ct pixel ", "messageId": "ct-not-live"}).Want(200)
	mid(r, "messageId")
	lines = append(lines, "photo ok "+norm(r.Body))
	row("photo row", str(r.Obj()["messageId"]))
	r = c.post(base+"/send-photo", map[string]any{"filePath": png}).Want(200)
	mid(r, "messageId")
	lines = append(lines, "photo bare "+norm(r.Body))
	row("photo bare row", str(r.Obj()["messageId"]))

	// route: GET /api/threads/:threadId/providers/:providerId/acp-commands
	call("acp none", "GET", base+"/providers/ct-no-such-provider/acp-commands", nil)
	llm := ctLLM(t)
	p, _ := ctProvider(t, c, llm, "custom")
	sub(str(p["id"]), "<custom>")
	call("acp not acp", "GET", base+"/providers/"+esc(str(p["id"]))+"/acp-commands", nil)
	noCmd := uniq("ct-acp")
	sub(noCmd, "<nocmd>")
	c.post("/api/providers", map[string]any{"id": noCmd, "name": "CT acp", "type": "acp", "enabled": true}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(noCmd)) })
	call("acp no command", "GET", base+"/providers/"+esc(noCmd)+"/acp-commands", nil)
	for _, cmd := range []string{"gemini", "agy-acp"} {
		id := uniq("ct-acp")
		sub(id, "<"+cmd+">")
		c.post("/api/providers", map[string]any{"id": id, "name": "CT " + cmd, "type": "acp", "acpCommand": cmd, "enabled": true}).Want(201)
		t.Cleanup(func() { c.del("/api/providers/" + esc(id)) })
		call("acp "+cmd, "GET", base+"/providers/"+esc(id)+"/acp-commands", nil)
	}

	// route: POST /api/threads/:id/compact
	call("compact none", "POST", "/api/threads/ct-no-such-thread/compact", nil)

	// route: GET /api/threads/:threadId/subagents/live
	call("subagents live", "GET", base+"/subagents/live", nil)

	// route: POST /api/voice/send
	call("voice empty", "POST", "/api/voice/send", map[string]any{})
	call("voice blank", "POST", "/api/voice/send", map[string]any{"text": ""})
	call("voice number", "POST", "/api/voice/send", map[string]any{"text": 42})
	call("voice no context", "POST", "/api/voice/send", map[string]any{"text": "hello", "chatId": "123"})
	call("voice numeric chat", "POST", "/api/voice/send", map[string]any{"text": "hello", "chatId": 123})

	goldenCompare(t, "threads_b97.golden", lines)
}
