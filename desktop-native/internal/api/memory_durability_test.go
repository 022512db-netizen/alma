package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Moving a memory between Permanent and Temporary sends only the metadata, so
// the server keeps its content as it is.
func TestMemoryUpdateDurabilitySendsOnlyMetadata(t *testing.T) {
	var method, path string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if err := NewClient(srv.URL).MemoryUpdateDurability(context.Background(), "m1", "temporary"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPut || path != "/api/memories/m1" {
		t.Fatalf("got %s %s", method, path)
	}
	if _, ok := body["content"]; ok {
		t.Fatalf("body carries content: %v", body)
	}
	meta, _ := body["metadata"].(map[string]any)
	if meta["durability"] != "temporary" || len(meta) != 1 {
		t.Fatalf("metadata = %v", body["metadata"])
	}
}
