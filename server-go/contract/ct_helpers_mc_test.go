//go:build contract

package contract

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"testing"
	"time"
)

// Helpers shared by the thread-briefs, project-suggestions, attachments,
// search, tool-group-summary, usage, data, gallery, image and presentations
// tests. Every name is prefixed mc.

// mcToken returns a lowercase alphanumeric token unique to this call — safe
// as an FTS search term, a brief object, or a message id without dashes.
func mcToken(prefix string) string {
	b := make([]byte, 6)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// mcPNG is a valid 1x1 PNG.
var mcPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

// mcMsg is one exported-format message (POST /api/data/import shape): the
// UIMessage plus the _dbId/_parentId columns the importer reads.
func mcMsg(id, parent, role string, parts ...any) map[string]any {
	m := map[string]any{"id": id, "role": role, "parts": parts, "_dbId": id}
	if parent != "" {
		m["_parentId"] = parent
	}
	return m
}

func mcText(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

// mcConversation builds alternating user/assistant messages (chained by
// _parentId) from texts, ids prefixed with prefix.
func mcConversation(prefix string, texts ...string) []any {
	var out []any
	parent := ""
	for i, s := range texts {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		id := prefix + hex.EncodeToString([]byte{byte(i)})
		out = append(out, mcMsg(id, parent, role, mcText(s)))
		parent = id
	}
	return out
}

// mcImportThread creates a thread with messages through POST
// /api/data/import (the only route that preserves ids and createdAt) and
// deletes it when the test ends. Returns the import results.
func mcImportThread(t *testing.T, c *ctClient, thread map[string]any) map[string]any {
	t.Helper()
	id := str(thread["id"])
	if id == "" {
		t.Fatal("mcImportThread: thread needs an id")
	}
	if _, ok := thread["title"]; !ok {
		thread["title"] = "ct import " + id
	}
	r := c.post("/api/data/import", map[string]any{"data": map[string]any{"threads": []any{thread}}}).Want(200).Obj()
	t.Cleanup(func() { c.del("/api/threads/" + esc(id)) })
	if got := dig(r, "results", "threads", "imported"); got != float64(1) {
		t.Fatalf("import thread %s: results %v", id, r["results"])
	}
	return r
}

// mcRaw sends body with an explicit Content-Type (empty = none) and extra
// headers.
func mcRaw(t *testing.T, method, path, ctype string, body []byte, hdr map[string]string) *ctResp {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, ctBase+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return &ctResp{Status: resp.StatusCode, Header: resp.Header, Body: data, t: t, what: method + " " + path}
}

// mcWorkspace creates a workspace on dir and deletes it when the test ends.
func mcWorkspace(t *testing.T, c *ctClient, dir string) map[string]any {
	t.Helper()
	ws := c.post("/api/workspaces", map[string]any{"path": dir, "name": uniq("ct ws")}).Want(201).Obj()
	id := str(ws["id"])
	if id == "" {
		t.Fatalf("POST /api/workspaces: no id in %v", ws)
	}
	t.Cleanup(func() { c.del("/api/workspaces/" + esc(id)) })
	return ws
}

// mcToolModel points settings.toolModel.model at model for the test, and
// clears it afterwards when it was unset before (ctPatchSettings only
// restores keys that existed).
func mcToolModel(t *testing.T, c *ctClient, model string) {
	t.Helper()
	before := c.get("/api/settings").Want(200).Obj()
	prev := str(dig(before, "toolModel", "model"))
	ctPatchSettings(t, c, map[string]any{"toolModel": map[string]any{"model": model}})
	t.Cleanup(func() {
		c.put("/api/settings", map[string]any{"toolModel": map[string]any{"model": prev}})
	})
}

// mcExact turns a decoded JSON value into an assertShape shape that matches
// exactly that value (objects key by key; no string may look like a type
// name).
func mcExact(v any) any {
	switch x := v.(type) {
	case map[string]any:
		o := obj{}
		for k, e := range x {
			o[k] = mcExact(e)
		}
		return o
	case []any:
		// assertShape cannot compare slices; arrays only check their type.
		return arr{}
	default:
		return v
	}
}
