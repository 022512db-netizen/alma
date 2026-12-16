package markdown

import (
	"fmt"
	"testing"
)

func TestImageCacheBoundedLRU(t *testing.T) {
	var ic imageCache
	e1, loaded := ic.loadOrStore("img-1", 3)
	if loaded || e1 == nil {
		t.Fatalf("first insert: loaded=%v e=%v", loaded, e1)
	}
	e2, _ := ic.loadOrStore("img-2", 3)
	_, _ = ic.loadOrStore("img-3", 3)

	// Touch img-1 so img-2 becomes the least recently used entry.
	e1Again, loaded := ic.loadOrStore("img-1", 3)
	if !loaded || e1Again != e1 {
		t.Fatalf("expected cache hit for img-1")
	}

	// Inserting img-4 should evict img-2 while keeping img-1 and img-3.
	_, loaded = ic.loadOrStore("img-4", 3)
	if loaded {
		t.Fatalf("img-4 should be a miss")
	}
	if got := len(ic.m); got != 3 {
		t.Fatalf("cache len = %d, want 3", got)
	}
	if _, ok := ic.m["img-2"]; ok {
		t.Fatalf("expected img-2 to be evicted (e2=%p)", e2)
	}
	for _, k := range []string{"img-1", "img-3", "img-4"} {
		if _, ok := ic.m[k]; !ok {
			t.Fatalf("expected %s to remain cached", k)
		}
	}

	// Stress default limit.
	var def imageCache
	for i := range maxMarkdownImages + 32 {
		def.loadOrStore(fmt.Sprintf("u-%d", i), 0)
	}
	if got := len(def.m); got != maxMarkdownImages {
		t.Fatalf("default cache len = %d, want %d", got, maxMarkdownImages)
	}
}
