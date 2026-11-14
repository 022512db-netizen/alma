//go:build contract

package contract

import (
	"strings"
	"testing"
)

// Local embedding models are downloaded from HuggingFace, so a successful
// POST /api/local-embeddings/download is never sent: only its validation.
//
// DELETE /api/local-embeddings/models/:modelId resolves the id against the
// curated model list only; anything else is a 404, never a path.

func TestLocalEmbeddings(t *testing.T) {
	c := newClient(t)

	// route: GET /api/local-embeddings/models
	m := c.get("/api/local-embeddings/models").Want(200).Obj()
	assertShape(t, "models", m, obj{"models": arr{obj{
		"id": "string", "name": "string", "huggingfaceId": "string", "dimensions": "number",
		"sizeLabel": "string", "description": "string", "downloaded": "bool",
	}}})
	if len(m["models"].([]any)) == 0 {
		t.Fatalf("no curated local embedding models")
	}

	// route: GET /api/local-embeddings/progress
	assertShape(t, "progress", c.get("/api/local-embeddings/progress").Want(200).Obj(),
		obj{"status": "idle", "modelId": "null", "progress": 0.0})

	// route: POST /api/local-embeddings/download
	errContains(t, c.post("/api/local-embeddings/download", map[string]any{}).Want(400), "modelId is required")
	errContains(t, c.post("/api/local-embeddings/download", map[string]any{"modelId": ""}).Want(400), "modelId is required")

	// route: DELETE /api/local-embeddings/models/:modelId
	// A curated model that was never downloaded deletes as a no-op success.
	var absent string
	for _, x := range m["models"].([]any) {
		if dig(x, "downloaded") == false {
			absent = str(dig(x, "id"))
			break
		}
	}
	if absent != "" {
		assertShape(t, "delete absent", c.del("/api/local-embeddings/models/"+esc(absent)).Want(200).Obj(), obj{"success": true})
	}
	// An id that is not on the list is a 404, traversal included.
	for _, id := range []string{uniq("ct-none"), "%2E%2E", "a%2F..%2F..%2Fx"} {
		r := c.del("/api/local-embeddings/models/" + id).Want(404)
		if got := str(r.Obj()["error"]); !strings.HasPrefix(got, "Unknown model: ") {
			t.Errorf("delete %s error = %q", id, got)
		}
	}
	assertShape(t, "progress after delete", c.get("/api/local-embeddings/progress").Want(200).Obj(), obj{"status": "idle"})
}
