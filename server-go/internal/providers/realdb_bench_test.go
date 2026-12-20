//go:build unix

package providers

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/modelcaps"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

// BenchmarkRealDBProviders is GET /api/providers on a copy of a real
// database (ALMA_BENCH_DB; skipped without one), with no plugin providers.
//
//	ALMA_BENCH_DB=/path/chat_threads.db go test -run '^$' -bench BenchmarkRealDBProviders ./internal/providers/
func BenchmarkRealDBProviders(b *testing.B) {
	path := os.Getenv("ALMA_BENCH_DB")
	if path == "" {
		b.Skip("ALMA_BENCH_DB not set")
	}
	db, err := store.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { db.Close() })
	dbf := func() *sql.DB { return db }
	reg := router.New("")
	s := &Service{DB: dbf, Caps: &modelcaps.Catalog{DB: dbf},
		Bridge: &nodebridge.Client{GoPluginSet: func(context.Context) bool { return true }}}
	s.Register(reg)
	get := func() int {
		req := httptest.NewRequest("GET", "/api/providers", nil)
		w := httptest.NewRecorder()
		if err := reg.Lookup(req).Handler(w, req, nil, false); err != nil {
			b.Fatal(err)
		}
		if w.Code != 200 {
			b.Fatalf("status %d", w.Code)
		}
		return w.Body.Len()
	}
	size := get()
	var took []time.Duration
	b.ReportAllocs()
	b.ResetTimer()
	cpu0 := processCPU()
	for b.Loop() {
		start := time.Now()
		get()
		took = append(took, time.Since(start))
	}
	b.ReportMetric(float64(processCPU()-cpu0)/float64(len(took)), "cpu-ns/op")
	b.ReportMetric(float64(size), "resp-bytes")
	slices.Sort(took)
	b.ReportMetric(float64(took[len(took)/2]), "p50-ns")
	b.ReportMetric(float64(took[min(len(took)-1, len(took)*95/100)]), "p95-ns")
}

func processCPU() int64 {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return ru.Utime.Nano() + ru.Stime.Nano()
}
