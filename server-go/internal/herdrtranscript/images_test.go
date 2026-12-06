package herdrtranscript

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestImageStorePutConcurrentUniqueTemp(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("fake-jpeg-bytes-for-concurrent-put-check")
	b64 := base64.StdEncoding.EncodeToString(raw)

	const workers = 12
	var wg sync.WaitGroup
	names := make([]string, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			// Separate ImageStore instances simulate Node and Go writing concurrently.
			store := NewImageStore(dir)
			names[idx] = store.Put(b64, "image/jpeg")
		}(i)
	}
	wg.Wait()

	want := names[0]
	if want == "" {
		t.Fatal("expected non-empty image name")
	}
	for i, got := range names {
		if got != want {
			t.Fatalf("worker %d returned %q, want %q", i, got, want)
		}
	}
	gotBytes, err := os.ReadFile(filepath.Join(dir, want))
	if err != nil {
		t.Fatalf("read stored image: %v", err)
	}
	if string(gotBytes) != string(raw) {
		t.Fatalf("stored bytes mismatch: got %q, want %q", gotBytes, raw)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}
}
