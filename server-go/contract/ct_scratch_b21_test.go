//go:build contract

package contract

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestCtScratchB21 walks the scratch tray (「加入参考」) through every kind
// the Go port takes (B21): create with its validation, the stored copies
// (data:, an absolute path, file://, http(s) from a loopback server in this
// process), list, promote (file and image in Go, text through Node's
// snippet), delete, and the broadcasts each step sends. Node, Go and
// go-proxy share one golden.
func TestCtScratchB21(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, nil)["id"])
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA is not set; run server-go/scripts/contract.sh")
	}

	png := []byte("\x89PNG\r\n\x1a\nct-scratch-b21")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pic.png":
			w.Header().Set("Content-Type", "image/png; charset=binary")
			w.Write(png)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	src := filepath.Join(t.TempDir(), "ct shot.png")
	if err := os.WriteFile(src, png, 0o644); err != nil {
		t.Fatal(err)
	}

	var lines []string
	var ids []string
	norm := func(v any) string {
		b, _ := json.Marshal(v)
		s := string(b)
		for i, id := range ids {
			s = strings.ReplaceAll(s, id, "<id"+string(rune('1'+i))+">")
		}
		esc := func(p string) string { b, _ := json.Marshal(p); return strings.Trim(string(b), `"`) }
		s = strings.ReplaceAll(s, esc(filepath.Dir(src)), "<tmp>")
		s = strings.ReplaceAll(s, esc(data), "<data>")
		s = strings.ReplaceAll(s, srv.URL, "<srv>")
		s = strings.ReplaceAll(s, tid, "<thread>")
		s = strings.ReplaceAll(s, `\\`, "/") // Windows separators
		s = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z`).ReplaceAllString(s, "<ts>")
		s = regexp.MustCompile(`alma://snippet/[A-Za-z0-9_-]+`).ReplaceAllString(s, "alma://snippet/<snip>")
		s = regexp.MustCompile(`"id":"[A-Za-z0-9_-]{6,}"`).ReplaceAllStringFunc(s, func(m string) string {
			if strings.Contains(m, "<id") {
				return m
			}
			return `"id":"<other>"`
		})
		return s
	}
	ours := func(m map[string]any) bool {
		switch m["type"] {
		case "scratch_refs_changed":
			for _, id := range ids {
				if dig(m, "data", "ids", 0) == id {
					return true
				}
			}
		case "reference_snippet_created":
			return dig(m, "data", "threadId") == tid
		}
		return false
	}
	step := func(name string, r *ctResp) map[string]any {
		var body any
		if len(r.Body) > 0 {
			json.Unmarshal(r.Body, &body)
		}
		lines = append(lines, name+" "+itoa(r.Status)+" "+norm(body))
		m, _ := body.(map[string]any)
		return m
	}
	create := func(name string, payload map[string]any) map[string]any {
		mark := ws.mark()
		m := step(name, c.post("/api/refs/scratch", payload))
		if id := str(m["id"]); id != "" {
			ids = append(ids, id)
			t.Cleanup(func() { c.del("/api/refs/scratch/" + esc(id)) })
			lines[len(lines)-1] = name + " 200 " + norm(m) // re-normalize with the id known
			ev := ws.waitFor(mark, 5*time.Second, name+" broadcast", ours)
			lines = append(lines, "  ws "+str(ev["type"])+" "+norm(ev["data"]))
			created, _ := time.Parse(time.RFC3339, str(m["createdAt"]))
			expires, _ := time.Parse(time.RFC3339, str(m["expiresAt"]))
			if d := expires.Sub(created); d < 30*time.Minute-time.Second || d > 30*time.Minute+time.Second {
				t.Fatalf("%s: expires %v after creation, want 30m", name, d)
			}
		}
		return m
	}

	// route: POST /api/refs/scratch
	create("missing payload", map[string]any{"kind": "text"})
	create("unknown kind", map[string]any{"kind": "video", "payload": map[string]any{"x": 1}})
	create("empty text", map[string]any{"kind": "text", "payload": map[string]any{"text": " \r\n "}})
	create("web ftp", map[string]any{"kind": "web", "payload": map[string]any{"url": "ftp://example.invalid/x"}})
	create("file no uri", map[string]any{"kind": "file", "payload": map[string]any{"fileUri": "alma://thread/x"}})
	create("image no url", map[string]any{"kind": "image", "payload": map[string]any{"url": "  "}})

	txt := create("text", map[string]any{"kind": "text", "threadId": tid, "payload": map[string]any{
		"text": "  first line of a ct passage that runs on past forty characters\r\nsecond  ", "url": "https://example.invalid/a", "title": "A page",
	}})
	create("text label", map[string]any{"kind": "text", "label": "  a   long   label " + strings.Repeat("x", 90) + "  ", "payload": map[string]any{"text": "short"}})
	create("web", map[string]any{"kind": "web", "payload": map[string]any{"url": " https://example.invalid/page ", "title": "  ", "text": "body\r\ntext"}})
	file := create("file", map[string]any{"kind": "file", "workspaceId": "ct-ws", "payload": map[string]any{"fileUri": "alma://file/ct%20dir/notes%20one.md"}})
	dataImg := create("image data", map[string]any{"kind": "image", "payload": map[string]any{"url": "data:image/png;base64,iVBORw0KGgo=", "filename": "ct.png"}})
	absImg := create("image path", map[string]any{"kind": "image", "payload": map[string]any{"url": src}})
	fileURL := "file://" + filepath.ToSlash(src)
	if !strings.HasPrefix(fileURL, "file:///") {
		fileURL = "file:///" + filepath.ToSlash(src)
	}
	create("image file url", map[string]any{"kind": "image", "payload": map[string]any{"url": strings.ReplaceAll(fileURL, " ", "%20")}})
	httpImg := create("image http", map[string]any{"kind": "image", "payload": map[string]any{"url": srv.URL + "/pic.png"}})
	missImg := create("media http 404", map[string]any{"kind": "media", "payload": map[string]any{"url": srv.URL + "/gone.mp4", "mediaType": "video/mp4"}})

	for _, m := range []map[string]any{dataImg, absImg, httpImg} {
		p := str(dig(m, "payload", "path"))
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("stored copy of %s: %v", m["id"], err)
		}
		if m["id"] != dataImg["id"] && string(got) != string(png) {
			t.Fatalf("stored copy of %s = %q", m["id"], got)
		}
	}

	// route: GET /api/refs/scratch
	var listed []any
	for _, it := range c.get("/api/refs/scratch").Want(200).Obj()["items"].([]any) {
		for _, id := range ids {
			if dig(it, "id") == id {
				listed = append(listed, it)
			}
		}
	}
	// ORDER BY created_at DESC: rows made in the same millisecond tie, so
	// check the order and then sort by creation for the golden.
	pos := map[any]int{}
	for i, id := range ids {
		pos[id] = i
	}
	for i := 1; i < len(listed); i++ {
		if str(dig(listed[i-1], "createdAt")) < str(dig(listed[i], "createdAt")) {
			t.Fatalf("scratch list is not newest first: %v", listed)
		}
	}
	sort.SliceStable(listed, func(i, j int) bool { return pos[dig(listed[i], "id")] > pos[dig(listed[j], "id")] })
	lines = append(lines, "list "+norm(listed))

	// route: POST /api/refs/scratch/:id/promote
	promote := func(name, id string, body any) {
		mark := ws.mark()
		r := c.post("/api/refs/scratch/"+esc(id)+"/promote", body)
		step(name, r)
		if r.Status == 200 {
			ev := ws.waitFor(mark, 5*time.Second, name+" broadcast", ours)
			lines = append(lines, "  ws "+str(ev["type"])+" "+norm(ev["data"]))
			if strings.Contains(string(r.Body), "alma://snippet/") {
				ev := ws.waitFor(mark, 5*time.Second, name+" snippet broadcast", func(m map[string]any) bool {
					return m["type"] == "reference_snippet_created" && ours(m)
				})
				lines = append(lines, "  ws "+str(ev["type"])+" "+norm(ev["data"]))
				var o map[string]any
				json.Unmarshal(r.Body, &o)
				snip := strings.TrimPrefix(str(o["uri"]), "alma://snippet/")
				t.Cleanup(func() { c.del("/api/refs/snippets/" + esc(snip)) })
			}
		}
	}
	promote("promote missing", "scr-ct-nope", map[string]any{})
	promote("promote file", str(file["id"]), map[string]any{})
	promote("promote file again", str(file["id"]), nil)
	promote("promote image", str(httpImg["id"]), map[string]any{})
	promote("promote media no copy", str(missImg["id"]), map[string]any{})
	promote("promote text", str(txt["id"]), map[string]any{"threadId": tid})

	// route: DELETE /api/refs/scratch/:id
	del := func(name, id string) {
		mark := ws.mark()
		r := c.del("/api/refs/scratch/" + esc(id))
		step(name, r)
		if strings.Contains(string(r.Body), "true") {
			ev := ws.waitFor(mark, 5*time.Second, name+" broadcast", ours)
			lines = append(lines, "  ws "+str(ev["type"])+" "+norm(ev["data"]))
		}
	}
	del("delete missing", "scr-ct-nope")
	del("delete data image", str(dataImg["id"]))
	if _, err := os.Stat(str(dig(dataImg, "payload", "path"))); !os.IsNotExist(err) {
		t.Fatalf("deleted scratch kept its copy: %v", err)
	}
	del("delete again", str(dataImg["id"]))
	del("delete kept image", str(httpImg["id"]))
	if _, err := os.Stat(str(dig(absImg, "payload", "path"))); err != nil {
		t.Fatalf("a live copy went missing: %v", err)
	}

	out := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "scratch-b21.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", out)
		return
	}
	want, _ := os.ReadFile(golden)
	if out != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, out, want)
	}
}
