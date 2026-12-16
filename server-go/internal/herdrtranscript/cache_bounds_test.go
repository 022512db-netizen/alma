package herdrtranscript

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAgyCapPutAndImageStoreSeenBounds(t *testing.T) {
	m := map[string]int{}
	var order []string
	for i := range 5 {
		agyCapPut(m, &order, fmt.Sprintf("k%d", i), i, 3)
	}
	if len(m) != 3 || len(order) != 3 {
		t.Fatalf("m=%v order=%v", m, order)
	}
	// Refresh k2 so k3 is evicted next.
	agyCapPut(m, &order, "k2", 20, 3)
	agyCapPut(m, &order, "k5", 5, 3)
	if _, ok := m["k3"]; ok {
		t.Fatalf("expected k3 evicted, got %v", m)
	}
	if m["k2"] != 20 {
		t.Fatalf("k2 = %d, want 20", m["k2"])
	}

	st := NewImageStore(t.TempDir())
	for i := range maxImageSeen + 5 {
		st.seen[fmt.Sprintf("f-%d.png", i)] = true
	}
	name := st.PutRaw([]byte("pngdata"), "image/png")
	if name == "" {
		t.Fatal("PutRaw failed")
	}
	if len(st.seen) > maxImageSeen {
		t.Fatalf("ImageStore.seen len = %d, want <= %d", len(st.seen), maxImageSeen)
	}
}

func TestOngoingScanTrimBoundsLineScans(t *testing.T) {
	dir := t.TempDir()
	o := NewOngoingScan(func() float64 { return 1000 })
	for i := range maxOngoingScans + 12 {
		p := filepath.Join(dir, fmt.Sprintf("t-%d.jsonl", i))
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		o.AgyCrons(p)
		o.Of(Claude, p, "", 1000)
	}
	if got := len(o.agy.m); got > maxOngoingScans {
		t.Fatalf("o.agy.m len = %d, want <= %d", got, maxOngoingScans)
	}
	if got := len(o.claude.m); got > maxOngoingScans {
		t.Fatalf("o.claude.m len = %d, want <= %d", got, maxOngoingScans)
	}
}
