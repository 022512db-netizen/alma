package embedrun

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"
)

// A mapped model's 8-bit weights are slices of the file data, and the net
// runs from them exactly as from a copy.
func TestMappedNetAliasesWeights(t *testing.T) {
	path := filepath.Join("testdata", "tiny.onnx")
	b, unmap, err := mapFile(path)
	if err != nil {
		t.Skipf("no file mapping here: %v", err)
	}
	defer unmap()
	mapped, err := parseNetIn(b, true)
	if err != nil {
		t.Fatal(err)
	}
	read, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := parseNet(read)
	if err != nil {
		t.Fatal(err)
	}
	in := func(s []byte, lo []byte) bool {
		p, l := uintptr(unsafe.Pointer(unsafe.SliceData(s))), uintptr(unsafe.Pointer(unsafe.SliceData(lo)))
		return p >= l && p < l+uintptr(len(lo))
	}
	aliased := 0
	for name, w := range mapped.g.inits {
		c := copied.g.inits[name]
		if c == nil || w.dt != c.dt || !slices.Equal(w.b, c.b) || !slices.Equal(w.f, c.f) || !slices.Equal(w.i, c.i) {
			t.Fatalf("init %s differs between mapped and read", name)
		}
		if len(c.b) > 0 && in(c.b, read) {
			t.Fatalf("init %s: read net keeps the file buffer", name)
		}
		if len(w.b) == 0 || !in(w.b, b) {
			continue // not raw data (a zero point as int32_data, say)
		}
		if cap(w.b) != len(w.b) {
			t.Fatalf("init %s: weights slice not capped at its own data", name)
		}
		aliased++
	}
	if aliased == 0 {
		t.Fatal("no 8-bit weights read from the mapping")
	}
	feeds := func() map[string]*tensor {
		return map[string]*tensor{
			"input_ids":      {dt: dtInt64, shape: []int{1, 4}, i: []int64{0, 5, 7, 2}},
			"attention_mask": {dt: dtInt64, shape: []int{1, 4}, i: []int64{1, 1, 1, 1}},
			"token_type_ids": {dt: dtInt64, shape: []int{1, 4}, i: make([]int64, 4)},
		}
	}
	a, err := mapped.run(t.Context(), feeds())
	if err != nil {
		t.Fatal(err)
	}
	c, err := copied.run(t.Context(), feeds())
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range c {
		if a[k] == nil || !slices.Equal(a[k].f, v.f) {
			t.Fatalf("output %s differs between mapped and read nets", k)
		}
	}
}

// A mapped net is collected like any other (its cleanup then unmaps).
func TestLoadNetMappedIsCollected(t *testing.T) {
	path := filepath.Join("testdata", "tiny.onnx")
	if _, unmap, err := mapFile(path); err != nil {
		t.Skipf("no file mapping here: %v", err)
	} else {
		unmap()
	}
	n, err := loadNet(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	runtime.AddCleanup(n, func(c chan struct{}) { close(c) }, done)
	n = nil
	for range 50 {
		runtime.GC()
		select {
		case <-done:
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("net never collected")
}
