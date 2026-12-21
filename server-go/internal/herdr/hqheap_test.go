//go:build darwin || linux

package herdr

import (
	"os"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"testing"
)

// TestHQHeap runs the HQ fixture for a minute of polls (a quarter of them
// still) and reports the live heap after a collection, and the heap the
// polls allocate: HERDR_HEAP_OUT=<file> writes the in-use heap profile.
func TestHQHeap(t *testing.T) {
	out := os.Getenv("HERDR_HEAP_OUT")
	if out == "" {
		t.Skip("HERDR_HEAP_OUT not set")
	}
	rg := newHQRig(t, nil)
	for k := 0; k < 30; k++ {
		rg.core.still.Store(k%4 == 3)
		rg.tick()
	}
	live := func() (uint64, uint64) {
		runtime.GC()
		runtime.GC()
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64(), s[1].Value.Uint64()
	}
	l, objs := live()
	writeHeap(t, out+".before")
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	a0 := ms.TotalAlloc
	for k := 0; k < 30; k++ {
		rg.core.still.Store(k%4 == 3)
		rg.tick()
	}
	runtime.ReadMemStats(&ms)
	t.Logf("heap live %.2f MB, objects %.2f MB, allocated per poll %.2f MB", float64(l)/1e6, float64(objs)/1e6, float64(ms.TotalAlloc-a0)/30/1e6)
	runtime.GC()
	writeHeap(t, out)
	runtime.KeepAlive(rg)
}

func writeHeap(t *testing.T, file string) {
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := pprof.Lookup("heap").WriteTo(f, 0); err != nil {
		t.Fatal(err)
	}
}
