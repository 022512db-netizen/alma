//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"testing"
)

// The server runs on this host, so the test seeds a fake model file in the
// models directory the server reports; no real model is ever downloaded
// (download is only called for an id whose file already exists).
func TestWhisperModels(t *testing.T) {
	c := newClient(t)

	// route: GET /api/whisper/models
	m := c.get("/api/whisper/models").Want(200).Obj()
	assertShape(t, "whisper models", m, obj{"downloadedModels": arr{"string"}, "downloadingModels": obj{}, "failedModels": obj{}, "modelsDir": "string"})
	dir := str(m["modelsDir"])
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("models dir %s not on this host: %v", dir, err)
	}
	listed := func() map[string]bool {
		out := map[string]bool{}
		for _, id := range c.get("/api/whisper/models").Want(200).Obj()["downloadedModels"].([]any) {
			out[str(id)] = true
		}
		return out
	}

	const id = "base.en"
	path := filepath.Join(dir, "ggml-"+id+".bin")
	if _, err := os.Stat(path); err == nil {
		t.Skipf("%s already exists; not touching a real model", path)
	}
	ctTempFile(t, path, []byte("ct fake model"))
	// Only ggml-*.bin files are models.
	ctTempFile(t, filepath.Join(dir, "ct-notes.txt"), []byte("x"))
	if l := listed(); !l[id] || l["ct-notes"] || l["ct-notes.txt"] {
		t.Errorf("downloadedModels = %v, want %s only from the seeded files", l, id)
	}

	// route: POST /api/whisper/models/:modelId/download
	for _, bad := range []string{"huge", "base.EN", "ct"} {
		r := c.post("/api/whisper/models/"+esc(bad)+"/download", map[string]any{}).Want(400)
		if got := str(r.Obj()["error"]); got != "Invalid model ID: "+bad {
			t.Errorf("download %s error = %q", bad, got)
		}
	}
	dl := c.post("/api/whisper/models/"+id+"/download", map[string]any{}).Want(200).Obj()
	assertShape(t, "download existing", dl, obj{"success": true, "message": "Model already downloaded", "modelPath": path})

	// route: DELETE /api/whisper/models/:modelId
	del := c.del("/api/whisper/models/" + id).Want(200).Obj()
	assertShape(t, "delete", del, obj{"success": true, "message": "Model deleted"})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("model file still present after delete: %v", err)
	}
	if listed()[id] {
		t.Errorf("%s still listed after delete", id)
	}
	r := c.del("/api/whisper/models/" + id).Want(404)
	if got := str(r.Obj()["error"]); got != "Model not found" {
		t.Errorf("delete missing error = %q", got)
	}
	// Delete does not validate the id against the model list.
	c.del("/api/whisper/models/" + esc("ct-"+uniq("x"))).Want(404)
}

// DELETE /api/whisper/models/:modelId takes a single path segment: an id
// with ../ (decoded from %2F) is a 400 and deletes nothing outside the
// models directory.
func TestWhisperDeleteTraversal(t *testing.T) {
	c := newClient(t)
	// route: DELETE /api/whisper/models/:modelId
	dir := str(c.get("/api/whisper/models").Want(200).Obj()["modelsDir"])
	if _, err := os.Stat(dir); err != nil {
		t.Skipf("models dir not on this host: %v", err)
	}
	name := uniq("ct-outside")
	outside := filepath.Join(filepath.Dir(dir), name+".bin")
	ctTempFile(t, outside, []byte("not a model"))
	// ggml-../../../<name>.bin would resolve to <modelsDir>/../<name>.bin.
	id := "../../../" + name
	r := c.del("/api/whisper/models/" + esc(id)).Want(400)
	if got := str(r.Obj()["error"]); got != "Invalid model ID: "+id {
		t.Errorf("traversal error = %q", got)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("delete escaped the models directory: %v", err)
	}
	c.del("/api/whisper/models/%2E%2E").Want(400)
}
