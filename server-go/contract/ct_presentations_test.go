//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mcDeckSpec is a minimal valid presentation.json for outputPath.
func mcDeckSpec(id, title, outputPath, updatedAt string) map[string]any {
	return map[string]any{
		"version": 1, "revision": 3, "id": id, "title": title, "layout": "wide",
		"outputPath": outputPath, "assetBasePath": ".",
		"theme":  map[string]any{"name": "ct"},
		"story":  map[string]any{"audience": "a", "purpose": "p", "coreMessage": "m", "narrative": []any{"x"}},
		"design": map[string]any{"visualDirection": "v", "imageDirection": "i"},
		"slides": []any{
			map[string]any{"id": "s1", "layoutKey": "title", "elements": []any{
				map[string]any{"type": "text", "id": "t1", "x": 1, "y": 1, "w": 4, "h": 1, "text": "  Hello " + title + "  "},
			}},
			map[string]any{"id": "s2", "layoutKey": "chart", "elements": []any{
				map[string]any{"type": "chart", "id": "c1", "x": 0.5, "y": 1, "w": 8, "h": 4, "zIndex": 2, "chartType": "column",
					"categories": []any{"Q1", "Q2"}, "series": []any{map[string]any{"name": "Rev", "values": []any{3, 5}}}},
				map[string]any{"type": "shape", "id": "sh1", "x": 0, "y": 0, "w": 1, "h": 1, "shape": "ellipse"},
			}},
		},
		"createdAt": "2026-01-01T00:00:00.000Z", "updatedAt": updatedAt,
	}
}

func mcWriteDeck(t *testing.T, root string, spec map[string]any) {
	t.Helper()
	dir := filepath.Join(root, ".alma", "presentations", str(spec["id"]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(spec)
	if err := os.WriteFile(filepath.Join(dir, "presentation.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mcTempRoot(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestPresentationsModel: the editable element model read from the durable
// presentation state behind a .pptx path.
// The test server runs on the same machine as the tests, so a workspace on
// a local temp dir is visible to it.
func TestPresentationsModel(t *testing.T) {
	c := newClient(t)
	root := mcTempRoot(t)
	ws := mcWorkspace(t, c, root)
	wid := str(ws["id"])
	wsRoot := str(ws["path"])
	if wsRoot == "" {
		wsRoot = root
	}

	// route: POST /api/presentations/model
	for _, tc := range []struct {
		body   map[string]any
		status int
		err    string
	}{
		{map[string]any{"filePath": "deck.pptx"}, 400, "workspaceId is required"},
		{map[string]any{"workspaceId": wid}, 400, "filePath is required"},
		{map[string]any{"workspaceId": mcToken("nows"), "filePath": "deck.pptx"}, 404, "Workspace not found"},
		{map[string]any{"workspaceId": wid, "filePath": "../outside.pptx"}, 403, "Access denied"},
		{map[string]any{"workspaceId": wid, "filePath": "deck.pptx", "isExternal": true}, 400, "External presentation path must be absolute"},
	} {
		assertShape(t, "presentation model "+tc.err, c.post("/api/presentations/model", tc.body).Want(tc.status).Obj(), obj{"error": tc.err})
	}
	// No state directory yet.
	assertShape(t, "no presentation", c.post("/api/presentations/model", map[string]any{"workspaceId": wid, "filePath": "deck.pptx"}).Want(200).Obj(),
		obj{"presentation": nil})

	deckID := mcToken("ctdeck")
	mcWriteDeck(t, wsRoot, mcDeckSpec(deckID, "Deck", "deck.pptx", "2026-01-02T00:00:00.000Z"))
	// An older state at the same output path loses to the newer one; an
	// invalid state and a deck for another path are ignored.
	mcWriteDeck(t, wsRoot, mcDeckSpec(mcToken("ctold"), "Old", "deck.pptx", "2025-01-01T00:00:00.000Z"))
	mcWriteDeck(t, wsRoot, mcDeckSpec(mcToken("ctother"), "Other", "sub/other.pptx", "2026-01-03T00:00:00.000Z"))
	bad := mcDeckSpec(mcToken("ctbad"), "Bad", "deck.pptx", "2027-01-01T00:00:00.000Z")
	bad["version"] = 2
	mcWriteDeck(t, wsRoot, bad)

	point := obj{
		"id": "string", "type": "chart-point", "label": "string", "x": "number", "y": "number", "w": "number", "h": "number",
		"zIndex": 2.5, "parentElementId": "c1", "chartPoint": obj{"chartElementId": "c1", "seriesIndex": float64(0), "pointIndex": "number"},
	}
	want := obj{"presentation": obj{
		"id": deckID, "revision": float64(3), "title": "Deck", "layout": "wide",
		"statePath": filepath.Join(".alma", "presentations", deckID, "presentation.json"),
		"slides": arr{obj{"id": "string", "index": "number", "elements": arr{obj{
			"id": "string", "type": "string", "label": "string", "x": "number", "y": "number", "w": "number", "h": "number", "zIndex": "number",
		}}}},
	}}
	check := func(what string, body map[string]any) {
		t.Helper()
		got := c.post("/api/presentations/model", body).Want(200).Obj()
		assertShape(t, what, got, want)
		slides := dig(got, "presentation", "slides").([]any)
		if len(slides) != 2 || dig(slides[1], "index") != float64(1) {
			t.Fatalf("%s: slides %v", what, slides)
		}
		assertShape(t, what+" text", dig(slides[0], "elements").([]any)[0],
			obj{"id": "t1", "type": "text", "label": "Hello Deck", "x": float64(1), "y": float64(1), "w": float64(4), "h": float64(1), "zIndex": float64(0)})
		els := dig(slides[1], "elements").([]any)
		if len(els) != 4 {
			t.Fatalf("%s: chart slide elements %v", what, els)
		}
		assertShape(t, what+" chart", els[0], obj{"id": "c1", "type": "chart", "label": "column chart", "zIndex": float64(2)})
		for i, id := range []string{"c1::series-0::point-0", "c1::series-0::point-1"} {
			assertShape(t, what+" point", els[1+i], point)
			if dig(els[1+i], "id") != id || dig(els[1+i], "chartPoint", "pointIndex") != float64(i) {
				t.Fatalf("%s: point %d = %v", what, i, els[1+i])
			}
			if !strings.HasPrefix(str(dig(els[1+i], "label")), "Rev · Q") {
				t.Fatalf("%s: point label %v", what, dig(els[1+i], "label"))
			}
		}
		assertShape(t, what+" shape", els[3], obj{"id": "sh1", "type": "shape", "label": "ellipse"})
	}
	check("relative path", map[string]any{"workspaceId": wid, "filePath": "deck.pptx"})
	check("dot path", map[string]any{"workspaceId": wid, "filePath": "./sub/../deck.pptx"})
	check("external absolute path", map[string]any{"workspaceId": wid, "filePath": filepath.Join(wsRoot, "deck.pptx"), "isExternal": true})
	// A presentationId pointing at a state for another path falls back to
	// the scan.
	check("stale presentationId", map[string]any{"workspaceId": wid, "filePath": "deck.pptx", "presentationId": mcToken("ctnone")})

	other := c.post("/api/presentations/model", map[string]any{"workspaceId": wid, "filePath": "sub/other.pptx"}).Want(200).Obj()
	assertShape(t, "other deck", other, obj{"presentation": obj{"title": "Other"}})
	assertShape(t, "unmatched path", c.post("/api/presentations/model", map[string]any{"workspaceId": wid, "filePath": "nope.pptx"}).Want(200).Obj(),
		obj{"presentation": nil})
}

// TestPresentationsPreview covers only the validation answers: a preview of
// an existing .pptx starts the presentation renderer (an on-demand download
// when missing), which the contract suite must not trigger.
func TestPresentationsPreview(t *testing.T) {
	c := newClient(t)
	root := mcTempRoot(t)
	ws := mcWorkspace(t, c, root)
	wid := str(ws["id"])
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// route: POST /api/presentations/preview
	long := strings.Repeat("s", 201)
	for _, tc := range []struct {
		body   map[string]any
		status int
		err    string
	}{
		{map[string]any{"workspaceId": wid}, 400, "filePath is required"},
		{map[string]any{"workspaceId": wid, "filePath": "d.pptx", "slideIndex": -1}, 400, "slideIndex must be a non-negative integer"},
		{map[string]any{"workspaceId": wid, "filePath": "d.pptx", "slideIndex": 1.5}, 400, "slideIndex must be a non-negative integer"},
		{map[string]any{"workspaceId": wid, "filePath": "d.pptx", "previewSessionId": 7}, 400, "previewSessionId must be a string no longer than 200 characters"},
		{map[string]any{"workspaceId": wid, "filePath": "d.pptx", "previewSessionId": long}, 400, "previewSessionId must be a string no longer than 200 characters"},
		{map[string]any{"filePath": "d.pptx", "isExternal": true}, 400, "External presentation path must be absolute"},
		{map[string]any{"filePath": "d.pptx"}, 400, "workspaceId is required"},
		{map[string]any{"workspaceId": mcToken("nows"), "filePath": "d.pptx"}, 404, "Workspace not found"},
		{map[string]any{"workspaceId": wid, "filePath": "../../x.pptx"}, 403, "Access denied"},
		{map[string]any{"workspaceId": wid, "filePath": "notes.txt"}, 400, "Only .pptx files can be previewed"},
		{map[string]any{"filePath": filepath.Join(root, "notes.txt"), "isExternal": true}, 400, "Only .pptx files can be previewed"},
		{map[string]any{"workspaceId": wid, "filePath": "missing.PPTX", "slideIndex": 0, "previewSessionId": "ct"}, 404, "File not found"},
		{map[string]any{"filePath": filepath.Join(root, "missing.pptx"), "isExternal": true}, 404, "File not found"},
	} {
		assertShape(t, "preview "+tc.err, c.post("/api/presentations/preview", tc.body).Want(tc.status).Obj(), obj{"error": tc.err})
	}
}
