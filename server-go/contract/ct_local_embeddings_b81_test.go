//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// B81: the local embedding models, now Go's — the catalog with its on-disk
// download state (both cache layouts), deleting a model (both id forms,
// unknown ids, traversal), and the download body checks, byte for byte.
// The "downloaded" models are seeded folders in the sandbox's data dir;
// nothing is downloaded, and a download that would start is never sent, so
// no model hub is contacted. Node, Go, go-proxy and TURNS share one golden.
func TestCtLocalEmbeddingsB81(t *testing.T) {
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA unset: the model cache is unknown")
	}
	cache := filepath.Join(data, "embedding-models")
	direct := filepath.Join(cache, "Xenova", "bge-small-en-v1.5")
	dashed := filepath.Join(cache, "models--Xenova--multilingual-e5-small")
	for _, d := range []string{direct, dashed} {
		if _, err := os.Stat(d); err == nil {
			t.Skipf("%s already exists; the test would delete it", d)
		}
	}
	for _, d := range []string{direct, dashed} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "ct-b81.onnx"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.RemoveAll(direct); os.RemoveAll(dashed) })

	c := newClient(t)
	var lines []string
	step := func(label string, res *ctResp) {
		t.Helper()
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+string(res.Body))
	}
	onDisk := func(label, d string) {
		_, err := os.Stat(d)
		lines = append(lines, label+" on disk: "+map[bool]string{true: "yes", false: "no"}[err == nil])
	}
	step("models", c.get("/api/local-embeddings/models"))
	step("delete all-MiniLM-L6-v2 (absent)", c.del("/api/local-embeddings/models/all-MiniLM-L6-v2"))
	step("delete bge by id", c.del("/api/local-embeddings/models/bge-small-en-v1.5"))
	onDisk("bge", direct)
	step("delete e5 by hf id", c.del("/api/local-embeddings/models/"+esc("Xenova/multilingual-e5-small")))
	onDisk("e5", dashed)
	step("models after", c.get("/api/local-embeddings/models"))
	for _, id := range []string{"ct-b81-none", "nope%20x", "%2E%2E", "Xenova%2F..%2F..%2Fx", "ALL-MINILM-L6-V2"} {
		step("delete "+id, c.del("/api/local-embeddings/models/"+id))
	}
	for _, b := range []map[string]any{{}, {"modelId": ""}, {"modelId": nil}, {"modelId": 0}, {"modelId": false}} {
		j, _ := json.Marshal(b)
		step("download "+string(j), c.post("/api/local-embeddings/download", b))
	}
	step("progress", c.get("/api/local-embeddings/progress"))
	goldenCompare(t, "local_embeddings_b81.golden", lines)
}
