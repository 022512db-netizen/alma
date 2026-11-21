package workspaces

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Trees built at once (an HTTP request and /ws/workspace connections) do
// not share a Collator: one kept state between calls and panicked.
func TestBuildTreeConcurrent(t *testing.T) {
	root := t.TempDir()
	for i := range 40 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("Fïle-%02d.txt", 40-i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				files, ok := buildTree(root, false, treeMaxEntries)
				if !ok || len(files) != 40 {
					t.Errorf("tree: ok=%v len=%d", ok, len(files))
					return
				}
			}
		}()
	}
	wg.Wait()
}
