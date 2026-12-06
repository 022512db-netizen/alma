package memories

import (
	"fmt"
	"math"
	"testing"
)

func makeBenchEmbRows(n, dim int) []embRow {
	rows := make([]embRow, n)
	var seed uint32 = 0x12345678
	nextRand := func() float32 {
		seed = seed*1664525 + 1013904223
		return float32(float64(seed)/float64(0x100000000) - 0.5)
	}
	for i := 0; i < n; i++ {
		v := make([]float32, dim)
		if i > 0 && i%50 == 0 {
			base := rows[i-1].vec
			for d := 0; d < dim; d++ {
				v[d] = base[d] + nextRand()*0.05
			}
		} else {
			for d := 0; d < dim; d++ {
				v[d] = nextRand()
			}
		}
		rows[i] = embRow{id: fmt.Sprintf("mem-%04d", i), vec: v}
	}
	return rows
}

func TestFindSimilarPairsExactEquivalence(t *testing.T) {
	rows := makeBenchEmbRows(300, 384)
	const low = 0.75
	got, err := findSimilarPairs(rows, low, nil)
	if err != nil {
		t.Fatal(err)
	}
	var want []simPair
	for i := range rows {
		for j := i + 1; j < len(rows); j++ {
			sim := cosineSimilarity(rows[i].vec, rows[j].vec)
			if sim >= low {
				want = append(want, simPair{i: i, j: j, a: rows[i].id, b: rows[j].id, sim: sim})
			}
		}
	}
	if len(got) != len(want) {
		t.Fatalf("pair count mismatch: got %d, want %d", len(got), len(want))
	}
	for k := range want {
		if got[k].i != want[k].i || got[k].j != want[k].j || math.Abs(got[k].sim-want[k].sim) > 1e-12 {
			t.Fatalf("pair[%d] mismatch: got %+v, want %+v", k, got[k], want[k])
		}
	}
}

func BenchmarkG5a_MemorySleepNaive(b *testing.B) {
	rows := makeBenchEmbRows(2000, 384)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hits := 0
		for a := range rows {
			for c := a + 1; c < len(rows); c++ {
				if cosineSimilarity(rows[a].vec, rows[c].vec) >= 0.75 {
					hits++
				}
			}
		}
		if hits == 0 {
			b.Fatal("expected hits")
		}
	}
}

func BenchmarkG5b_MemorySleepOptimized(b *testing.B) {
	rows := makeBenchEmbRows(2000, 384)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pairs, err := findSimilarPairs(rows, 0.75, nil)
		if err != nil || len(pairs) == 0 {
			b.Fatalf("err=%v pairs=%d", err, len(pairs))
		}
	}
}
