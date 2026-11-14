//go:build contract

package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// b32Rec collects golden lines with the run's random names replaced.
type b32Rec struct {
	lines []string
	repl  []string // old, new pairs
}

func (r *b32Rec) norm(s string) string {
	for i := 0; i+1 < len(r.repl); i += 2 {
		if r.repl[i] != "" {
			s = strings.ReplaceAll(s, r.repl[i], r.repl[i+1])
		}
	}
	return s
}

func (r *b32Rec) line(format string, a ...any) {
	r.lines = append(r.lines, r.norm(fmt.Sprintf(format, a...)))
}

// resp records status and body; with headers, every response header but
// the per-connection ones.
func (r *b32Rec) resp(label string, res *ctResp, headers bool) {
	body := string(res.Body)
	if !utf8.ValidString(body) {
		body = fmt.Sprintf("<%d bytes, %x>", len(res.Body), res.Body)
	}
	r.line("%s -> %d %s", label, res.Status, body)
	if headers {
		r.headers("  ", res.Header)
	}
}

func (r *b32Rec) headers(indent string, h http.Header) {
	var keys []string
	for k := range h {
		switch strings.ToLower(k) {
		case "date", "connection", "keep-alive", "host":
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		r.line("%s%s: %s", indent, strings.ToLower(k), strings.Join(h[k], ", "))
	}
}

// TestCtMediaB32 records the B32 routes' answers in node mode
// (CT_UPDATE_GOLDEN=1); go, go-proxy and TURNS must match them byte for
// byte. Only loopback servers are involved.
func TestCtMediaB32(t *testing.T) {
	c := newClient(t)
	rec := &b32Rec{}

	// ---- generative-ui ----------------------------------------------------
	// route: POST /api/generative-ui/document
	for _, b := range []any{map[string]any{}, map[string]any{"html": nil}, map[string]any{"html": 5}, []any{}} {
		rec.resp(fmt.Sprintf("genui %s", b32JSON(b)), c.post("/api/generative-ui/document", b), false)
	}
	for _, b := range []map[string]any{
		{"html": "<p>light</p>"},
		{"html": "<p>dark é \u2028</p>", "isDark": true},
		{"html": "", "isDark": "true"},
	} {
		res := c.post("/api/generative-ui/document", b)
		sum := sha256.Sum256(res.Body)
		rec.line("genui %s -> %d len=%d sha256=%s", b32JSON(b), res.Status, len(res.Body), hex.EncodeToString(sum[:]))
		rec.headers("  ", res.Header)
	}

	// ---- gallery cache ------------------------------------------------------
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA is not set")
	}
	rec.repl = append(rec.repl, filepath.Dir(data), "<SANDBOX>")
	dir := filepath.Join(data, "gallery_cache")
	// A fixed name: the 404 bodies Node writes carry the path, and their
	// etags hash it. The sandbox is fresh on every run.
	sub := "ct-b32"
	if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(filepath.Join(dir, sub)) })
	mtime := time.Date(2026, 1, 2, 3, 4, 5, 678e6, time.UTC)
	for name, content := range map[string][]byte{"a.png": mcPNG, "b.webp": []byte("WEBP"), "c.JPG": []byte("J"), "d.txt": []byte("T"), ".h.png": []byte("H")} {
		f := filepath.Join(dir, sub, name)
		if err := os.WriteFile(f, content, 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(f, mtime, mtime)
	}
	os.MkdirAll(filepath.Join(dir, sub, "e.png"), 0o755)
	// route: USE /api/gallery/cache
	base := "/api/gallery/cache/" + sub + "/"
	for _, p := range []string{"a.png", "a.png?v=1", "b.webp", "c.JPG", "d.txt", ".h.png", "e.png", "missing.png", "a%2epng"} {
		rec.resp("gallery GET "+p, c.get(base+p), true)
	}
	head := c.do(http.MethodHead, base+"a.png", nil)
	rec.resp("gallery HEAD a.png", head, true)
	etag := c.get(base + "a.png").Header.Get("ETag")
	for _, hd := range [][2]string{{"If-None-Match", etag}, {"Range", "bytes=0-3"}, {"If-Modified-Since", "Fri, 02 Jan 2026 03:04:05 GMT"}} {
		hc := newClient(t)
		hc.hdr.Set(hd[0], hd[1])
		rec.resp("gallery GET a.png "+hd[0], hc.get(base+"a.png"), true)
	}

	// ---- image models ---------------------------------------------------------
	type seen struct {
		uri string
		h   http.Header
	}
	var mu sync.Mutex
	var reqs []seen
	listing := `{"models":[` +
		`{"name":"models/gemini-b32-flash-image","supportedGenerationMethods":["generateContent","countTokens"]},` +
		`{"name":"models/nano-banana-b32","supportedGenerationMethods":"generateContent"},` +
		`{"name":"models/imagen-b32-4","supportedGenerationMethods":["generateContent"]},` +
		`{"name":"models/gemini-b32-text","supportedGenerationMethods":["generateContent"]},` +
		`{"name":"models/gemini-b32-off-image","supportedGenerationMethods":["generateContent"]},` +
		`{"name":"models/gemini-b32-embed-image","supportedGenerationMethods":["embedContent"]},` +
		`{"name":"gemini-b32-bare-image","supportedGenerationMethods":["generateContent"]},` +
		`7,"x",{"supportedGenerationMethods":null}]}`
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reqs = append(reqs, seen{r.Method + " " + r.URL.RequestURI(), r.Header.Clone()})
		mu.Unlock()
		switch r.URL.Query().Get("key") {
		case "ok":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, listing)
		case "bom":
			fmt.Fprint(w, "\ufeff"+listing)
		case "500":
			w.WriteHeader(500)
			fmt.Fprint(w, listing)
		case "badjson":
			fmt.Fprint(w, "not json")
		case "empty":
			fmt.Fprint(w, `{"models":null}`)
		case "throws":
			fmt.Fprint(w, `{"models":[{"name":["image"],"supportedGenerationMethods":["generateContent"]}]}`)
		case "throws2":
			fmt.Fprint(w, `{"models":{"length":1}}`)
		case "nullroot":
			fmt.Fprint(w, `null`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(fake.Close)
	rec.repl = append(rec.repl, strings.TrimPrefix(fake.URL, "http://"), "<FAKE>")

	pid := uniq("ct-b32-img")
	rec.repl = append(rec.repl, pid, "<P>")
	c.post("/api/providers", map[string]any{"id": pid, "name": "CT b32 " + pid, "type": "custom", "apiFormat": "openai-chat", "apiKey": "k",
		"baseURL": fake.URL + "/v1", "enabled": true,
		"models": []any{"mock-chat", "ct-painter", "ct-auto", "Black-Forest/FLUX.1", "dall e 3", "x-imagen-y", "ximagen", "grok-2-imagine", "zz-gpt-image-2.5-ct"}}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(pid)) })
	db := ctDB(t)
	ctExec(t, db, `UPDATE providers SET available_models = ? WHERE id = ?`,
		`[{"id":"ct-painter","name":"Painter","capabilityOverrides":{"imageOutput":true}},{"id":"ct-auto","capabilities":{"imageOutput":true}},{"id":"mock-chat","capabilities":{"imageOutput":false}}]`, pid)

	models := func(label string) {
		t.Helper()
		mu.Lock()
		reqs = nil
		mu.Unlock()
		// route: GET /api/image/models
		res := c.get("/api/image/models")
		var body struct {
			Models    []map[string]any `json:"models"`
			Best      any              `json:"best"`
			HasGoogle any              `json:"hasGoogle"`
		}
		if err := json.Unmarshal(res.Body, &body); err != nil {
			t.Fatalf("%s: %s", label, res.Body)
		}
		var ours []string
		for _, m := range body.Models {
			v := str(m["value"])
			if strings.HasPrefix(v, pid+":") || m["provider"] == "Gemini" {
				ours = append(ours, b32JSON(m))
			}
		}
		best := "<other>"
		if b, _ := body.Best.(string); strings.HasPrefix(b, pid+":") || strings.Contains(b, "b32") {
			best = b
		}
		keys := b32Keys(t, res.Body)
		rec.line("image models %s -> %d keys=%v best=%s hasGoogle=%v", label, res.Status, keys, best, body.HasGoogle)
		for _, m := range ours {
			rec.line("  %s", m)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, q := range reqs {
			rec.line("  fake %s", q.uri)
			rec.headers("    ", q.h)
		}
	}
	google := func(key, baseURL string, enabled bool) {
		t.Helper()
		gid := uniq("ct-b32-g")
		c.post("/api/providers", map[string]any{"id": gid, "name": "CT b32 g", "type": "google", "apiKey": key, "baseURL": baseURL, "enabled": enabled,
			"models": []any{"gemini-b32-flash-image", "nano-banana-b32", "imagen-b32-4", "gemini-b32-text", "gemini-b32-bare-image", "gemini-b32-embed-image"}}).Want(201)
		defer c.del("/api/providers/" + esc(gid))
		models(fmt.Sprintf("google key=%q base=%s enabled=%v", key, rec.norm(baseURL), enabled))
	}
	models("no google")
	google("ok", fake.URL, true)
	google("ok", fake.URL+"/v1beta//", true)
	google("ok", fake.URL, false)
	google("", fake.URL, true)
	for _, k := range []string{"bom", "500", "badjson", "empty", "throws", "throws2", "nullroot", "missing"} {
		google(k, fake.URL, true)
	}
	google("ok", "http://127.0.0.1:9", true)

	// ---- image generate -------------------------------------------------------
	// route: POST /api/image/generate
	for _, b := range []any{
		map[string]any{}, []any{"x"}, map[string]any{"model": "", "prompt": "p"}, map[string]any{"model": "a:b"},
		map[string]any{"model": "a:b", "prompt": 1}, map[string]any{"model": "a:b", "prompt": "p"},
		map[string]any{"model": "plugin:x:y", "prompt": "p"}, map[string]any{"model": "plugin:x:y:", "prompt": "p"},
		map[string]any{"model": "plugin:ct-none:prov:m:n", "prompt": "p", "images": []any{"data:x", 1}, "aspectRatio": "auto"},
	} {
		rec.resp("image generate "+b32JSON(b), c.post("/api/image/generate", b), false)
	}

	// ---- presentations ----------------------------------------------------------
	root := mcTempRoot(t)
	rec.repl = append(rec.repl, root, "<ROOT>")
	ws := mcWorkspace(t, c, root)
	wid := str(ws["id"])
	rec.repl = append(rec.repl, wid, "<W>")
	os.WriteFile(filepath.Join(root, "deck.pptx"), []byte("not really a deck"), 0o644)
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644)
	remote := mcToken("ctb32remote")
	rec.repl = append(rec.repl, remote, "<R>")
	now := time.Now().UTC().Format(time.RFC3339)
	ctExec(t, db, `INSERT INTO workspaces (id, path, name, remote_host_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, remote, "/srv/b32", "ct b32 remote", "ct-host", now, now)
	t.Cleanup(func() { db.Exec(`DELETE FROM workspaces WHERE id = ?`, remote) })
	// route: POST /api/presentations/model
	for _, b := range []any{
		map[string]any{}, map[string]any{"workspaceId": 7, "filePath": "deck.pptx"}, map[string]any{"workspaceId": wid},
		map[string]any{"workspaceId": "nope", "filePath": "deck.pptx"}, map[string]any{"workspaceId": remote, "filePath": "deck.pptx"},
		map[string]any{"workspaceId": wid, "filePath": "../deck.pptx"}, map[string]any{"workspaceId": wid, "filePath": "..deck.pptx"},
		map[string]any{"workspaceId": wid, "filePath": "deck.pptx", "isExternal": 1},
		map[string]any{"workspaceId": wid, "filePath": "deck.pptx"}, map[string]any{"workspaceId": wid, "filePath": "sub/../deck.pptx", "presentationId": "nope"},
		map[string]any{"workspaceId": wid, "filePath": filepath.Join(root, "deck.pptx"), "isExternal": true},
	} {
		rec.resp("presentation model "+rec.norm(b32JSON(b)), c.post("/api/presentations/model", b), false)
	}
	// route: POST /api/presentations/preview
	for _, b := range []any{
		map[string]any{}, map[string]any{"filePath": "deck.pptx", "slideIndex": nil}, map[string]any{"filePath": "deck.pptx", "slideIndex": 2.5},
		map[string]any{"filePath": "deck.pptx", "previewSessionId": strings.Repeat("😀", 100)},
		map[string]any{"filePath": "deck.pptx", "previewSessionId": strings.Repeat("😀", 100) + "x"},
		map[string]any{"filePath": "deck.pptx", "isExternal": "y"}, map[string]any{"filePath": "deck.pptx"},
		map[string]any{"filePath": "deck.pptx", "workspaceId": "nope"}, map[string]any{"filePath": "deck.pptx", "workspaceId": remote},
		map[string]any{"filePath": "/etc/deck.pptx", "workspaceId": wid}, map[string]any{"filePath": "notes.txt", "workspaceId": wid},
		map[string]any{"filePath": ".pptx", "workspaceId": wid}, map[string]any{"filePath": "gone.PPTX", "workspaceId": wid},
		// An existing deck reaches the renderer, which is missing on purpose (contract.sh).
		map[string]any{"filePath": "deck.pptx", "workspaceId": wid, "slideIndex": 0, "previewSessionId": "ct"},
		map[string]any{"filePath": filepath.Join(root, "deck.pptx"), "isExternal": true},
	} {
		rec.resp("presentation preview "+rec.norm(b32JSON(b)), c.post("/api/presentations/preview", b), false)
	}

	goldenCompare(t, "media-b32.golden.txt", rec.lines)
}

func b32JSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// b32Keys is a JSON object's top-level keys in wire order.
func b32Keys(t *testing.T, b []byte) []string {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	type at struct {
		k string
		i int
	}
	var list []at
	for k, v := range raw {
		list = append(list, at{k, bytes.Index(b, append([]byte(b32JSON(k)+":"), v...))})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].i < list[j].i })
	keys := []string{}
	for _, e := range list {
		keys = append(keys, e.k)
	}
	return keys
}
