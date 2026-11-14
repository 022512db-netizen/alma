//go:build contract

package contract

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"testing"
)

var mcImportResultShape = obj{
	"success": true, "message": "Data imported successfully",
	"results": obj{
		"providers": mcCounts, "threads": mcCounts, "promptApps": mcCounts, "prompts": mcCounts,
		"workspaces": mcCounts, "mcpServers": mcCounts, "skills": mcCounts, "customThemes": mcCounts,
		"memories": mcCounts, "settings": obj{"imported": "bool"},
	},
}

var mcCounts = obj{"imported": "number", "skipped": "number"}

func mcUnzip(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatalf("export is not a zip: %v", err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("zip entry %s: %v", f.Name, err)
		}
		out[f.Name] = data
	}
	return out
}

func mcDecode(t *testing.T, what string, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return v
}

// TestDataExportImport takes a partial export, checks the archive, and
// re-imports only rows it created itself (new prompt, then the exported
// thread again), so other data is never replaced.
func TestDataExportImport(t *testing.T) {
	c := newClient(t)
	tid := mcToken("ctdata")
	mcImportThread(t, c, map[string]any{"id": tid, "title": "CT data " + tid, "messages": mcConversation(tid+"m", "ping", "pong")})

	pid := mcToken("ctprompt")
	prompt := map[string]any{"id": pid, "name": "CT prompt " + pid, "content": "Say " + pid, "sortOrder": 7}
	t.Cleanup(func() { c.del("/api/prompts/" + esc(pid)) })

	// route: POST /api/data/import
	for _, body := range []any{map[string]any{}, map[string]any{"data": nil}} {
		assertShape(t, "import without data", c.post("/api/data/import", body).Want(400).Obj(), obj{"error": "Invalid import data format"})
	}
	r := c.post("/api/data/import", map[string]any{"data": map[string]any{"prompts": []any{prompt}}}).Want(200).Obj()
	assertShape(t, "import prompt", r, mcImportResultShape)
	assertShape(t, "import prompt counts", r["results"], obj{"prompts": obj{"imported": float64(1), "skipped": float64(0)}, "threads": obj{"imported": float64(0), "skipped": float64(0)}, "settings": obj{"imported": false}})
	assertShape(t, "imported prompt", c.get("/api/prompts/"+esc(pid)).Want(200).Obj(), obj{"id": pid, "name": prompt["name"], "content": prompt["content"]})
	r = c.post("/api/data/import", map[string]any{"data": map[string]any{"prompts": []any{prompt}}}).Want(200).Obj()
	assertShape(t, "re-import prompt", r["results"], obj{"prompts": obj{"imported": float64(0), "skipped": float64(1)}})

	// route: GET /api/data/export
	resp := c.get("/api/data/export?include=threads,prompts").Want(200)
	if ct := resp.Header.Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("export Content-Type %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="alma-backup-\d{4}-\d{2}-\d{2}\.zip"$`).MatchString(cd) {
		t.Fatalf("export Content-Disposition %q", cd)
	}
	files := mcUnzip(t, resp.Body)
	if len(files) != 3 || files["manifest.json"] == nil || files["threads.json"] == nil || files["prompts.json"] == nil {
		names := []string{}
		for k := range files {
			names = append(names, k)
		}
		t.Fatalf("export entries %v", names)
	}
	manifest := mcDecode(t, "manifest", files["manifest.json"])
	assertShape(t, "manifest", manifest, obj{"version": float64(1), "exportedAt": "string", "includedData": arr{"string"}})
	if got := fmt.Sprint(dig(manifest, "includedData")); got != "[threads prompts]" {
		t.Fatalf("manifest includedData %s", got)
	}

	var exported map[string]any
	for _, th := range mcDecode(t, "threads.json", files["threads.json"]).([]any) {
		if dig(th, "id") == tid {
			exported = th.(map[string]any)
		}
	}
	if exported == nil {
		t.Fatalf("thread %s missing from the export", tid)
	}
	msgs, _ := exported["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("exported messages %v", exported["messages"])
	}
	assertShape(t, "exported message", msgs[0], obj{"id": "string", "role": "string", "parts": "array", "_dbId": "string", "_parentId": "string|null", "_depth": "number", "_createdAt": "string"})
	if dig(msgs[1], "_parentId") != dig(msgs[0], "_dbId") {
		t.Fatalf("exported parent chain %v", msgs)
	}
	found := false
	for _, p := range mcDecode(t, "prompts.json", files["prompts.json"]).([]any) {
		if dig(p, "id") == pid {
			found = true
		}
	}
	if !found {
		t.Fatalf("prompt %s missing from the export", pid)
	}

	// Repeated include= and the array form give the same entries.
	again := mcUnzip(t, c.get("/api/data/export?include=prompts&include=threads").Want(200).Body)
	if got := fmt.Sprint(dig(mcDecode(t, "manifest", again["manifest.json"]), "includedData")); got != "[threads prompts]" || len(again) != 3 {
		t.Fatalf("array include: manifest includedData %s, %d entries", got, len(again))
	}

	// Importing the export back is a no-op for rows that exist.
	r = c.post("/api/data/import", map[string]any{"data": map[string]any{"threads": []any{exported}}}).Want(200).Obj()
	assertShape(t, "re-import exported thread", r["results"], obj{"threads": obj{"imported": float64(0), "skipped": float64(1)}})
	got := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if m, _ := got["messages"].([]any); len(m) != 2 {
		t.Fatalf("thread after re-import has %d messages", len(m))
	}
}

// mcIndent2 is JSON.stringify(JSON.parse(b), null, 2) for compact JSON.
func mcIndent2(t *testing.T, b []byte) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestDataExportFaithful checks the archive's bytes, mode-independently:
// each section is JSON.stringify(rows, null, 2) of the same rows the list
// routes answer, entries come in Node's order with the manifest last, and a
// thread exported (by Go in go mode) imports back through Node's importer
// into the same conversation, with base64 images and large file data
// stripped.
func TestDataExportFaithful(t *testing.T) {
	c := newClient(t)
	pid := mcToken("ctfaith")
	c.post("/api/data/import", map[string]any{"data": map[string]any{"prompts": []any{
		map[string]any{"id": pid, "name": "CT faithful <&> " + pid, "content": "Line\nTwo \u2028 😀", "sortOrder": 3},
	}}}).Want(200)
	t.Cleanup(func() { c.del("/api/prompts/" + esc(pid)) })

	tid := mcToken("ctfaith")
	big := string(bytes.Repeat([]byte("A"), 10001))
	msgs := mcConversation(tid+"m", "hello <b>", "world")
	msgs[0].(map[string]any)["parts"] = []any{
		mcText("hello <b>"),
		map[string]any{"type": "image", "image": "data:image/png;base64,AAAA"},
		map[string]any{"type": "file", "data": big, "mediaType": "text/plain"},
		map[string]any{"type": "file", "data": "small", "mediaType": "text/plain"},
	}
	mcImportThread(t, c, map[string]any{"id": tid, "title": "CT faithful " + tid, "messages": msgs})

	// route: GET /api/data/export
	resp := c.get("/api/data/export?include=customThemes,prompts,%20threads%20,promptApps").Want(200)
	if !regexp.MustCompile(`^attachment; filename="alma-backup-\d{4}-\d{2}-\d{2}\.zip"$`).MatchString(resp.Header.Get("Content-Disposition")) {
		t.Fatalf("Content-Disposition %q", resp.Header.Get("Content-Disposition"))
	}
	zr, err := zip.NewReader(bytes.NewReader(resp.Body), int64(len(resp.Body)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if got := fmt.Sprint(names); got != "[threads.json promptApps.json prompts.json customThemes.json manifest.json]" {
		t.Fatalf("entry order %s", got)
	}
	files := mcUnzip(t, resp.Body)

	// Sections are the list routes' rows, indented as JSON.stringify(x, null, 2).
	for name, route := range map[string]string{"prompts.json": "/api/prompts", "promptApps.json": "/api/prompt-apps", "customThemes.json": "/api/custom-themes"} {
		if want := mcIndent2(t, c.get(route).Want(200).Body); string(files[name]) != want {
			t.Fatalf("%s differs from %s:\n got %.400s\nwant %.400s", name, route, files[name], want)
		}
	}
	manifest := string(files["manifest.json"])
	if !regexp.MustCompile(`^\{\n  "version": 1,\n  "exportedAt": "\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z",\n  "includedData": \[\n    "threads",\n    "promptApps",\n    "prompts",\n    "customThemes"\n  \]\n\}$`).MatchString(manifest) {
		t.Fatalf("manifest %s", manifest)
	}

	// threads.json is laid out as one JSON.stringify(allThreads, null, 2).
	var compact bytes.Buffer
	if err := json.Compact(&compact, files["threads.json"]); err != nil {
		t.Fatal(err)
	}
	if mcIndent2(t, compact.Bytes()) != string(files["threads.json"]) {
		t.Fatalf("threads.json is not 2-space JSON: %.300s", files["threads.json"])
	}
	var exported map[string]any
	for _, th := range mcDecode(t, "threads.json", files["threads.json"]).([]any) {
		if dig(th, "id") == tid {
			exported = th.(map[string]any)
		}
	}
	if exported == nil {
		t.Fatalf("thread %s missing", tid)
	}
	em := exported["messages"].([]any)
	if len(em) != 2 {
		t.Fatalf("messages %v", em)
	}
	parts := dig(em[0], "parts").([]any)
	if dig(parts[1], "image") != "[BASE64_IMAGE_STRIPPED]" || dig(parts[2], "data") != "[LARGE_DATA_STRIPPED]" || dig(parts[3], "data") != "small" || dig(parts[0], "text") != "hello <b>" {
		t.Fatalf("stripped parts %v", parts)
	}
	for _, k := range []string{"_dbId", "_parentId", "_slotId", "_depth", "_metadata", "_createdAt", "_updatedAt"} {
		if _, ok := em[1].(map[string]any)[k]; !ok {
			t.Fatalf("exported message lacks %s: %v", k, em[1])
		}
	}

	// The export imports back (Node's importer) into the same conversation.
	before := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	c.del("/api/threads/" + esc(tid))
	r := c.post("/api/data/import", map[string]any{"data": map[string]any{"threads": []any{exported}}}).Want(200).Obj()
	if got := dig(r, "results", "threads", "imported"); got != float64(1) {
		t.Fatalf("re-import %v", r["results"])
	}
	after := c.get("/api/threads/" + esc(tid)).Want(200).Obj()
	if fmt.Sprint(dig(after, "title")) != fmt.Sprint(dig(before, "title")) {
		t.Fatalf("title %v -> %v", dig(before, "title"), dig(after, "title"))
	}
	am, _ := after["messages"].([]any)
	if len(am) != 2 || dig(am[1], "message", "id") != dig(em[1], "id") || dig(am[1], "parentId") != dig(em[0], "_dbId") || fmt.Sprint(dig(am[0], "message", "parts")) != fmt.Sprint(dig(em[0], "parts")) {
		t.Fatalf("messages after re-import %v", am)
	}

	// An include that names nothing known still answers a manifest-only ZIP.
	only := mcUnzip(t, c.get("/api/data/export?include=nothing").Want(200).Body)
	if len(only) != 1 || !bytes.Contains(only["manifest.json"], []byte(`"includedData": []`)) {
		t.Fatalf("manifest-only export %v", only)
	}
}
