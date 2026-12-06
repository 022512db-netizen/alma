package app

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func naiveLCSCount(a, b []string) int {
	n, m := len(a), len(b)
	w := m + 1
	t := make([]int32, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			} else if x, y := t[(i+1)*w+j], t[i*w+j+1]; x >= y {
				t[i*w+j] = x
			} else {
				t[i*w+j] = y
			}
		}
	}
	return int(t[0])
}

func TestArtDiffLinesCorrectnessAndOptimality(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	vocab := []string{"alpha", "beta", "gamma", "delta", "eps", "zeta"}
	for trial := 0; trial < 80; trial++ {
		na := rng.Intn(40)
		nb := rng.Intn(40)
		a := make([]string, na)
		b := make([]string, nb)
		for i := range a {
			a[i] = vocab[rng.Intn(len(vocab))]
		}
		for j := range b {
			b[j] = vocab[rng.Intn(len(vocab))]
		}
		res := artDiffLines(strings.Join(a, "\n"), strings.Join(b, "\n"))
		// 1. Reconstruct both old and new from diff lines verbatim
		var gotA, gotB []string
		ctxCount, delCount, addCount := 0, 0, 0
		for _, l := range res.lines {
			switch l.kind {
			case artGCtx:
				gotA = append(gotA, l.text)
				gotB = append(gotB, l.text)
				ctxCount++
			case artGDel:
				gotA = append(gotA, l.text)
				delCount++
			case artGAdd:
				gotB = append(gotB, l.text)
				addCount++
			}
		}
		if strings.Join(gotA, "\n") != strings.Join(a, "\n") {
			t.Fatalf("trial %d: reconstructed old mismatch", trial)
		}
		if strings.Join(gotB, "\n") != strings.Join(b, "\n") {
			t.Fatalf("trial %d: reconstructed new mismatch", trial)
		}
		if delCount != res.removed || addCount != res.added {
			t.Fatalf("trial %d: counts mismatch del=%d/%d add=%d/%d", trial, delCount, res.removed, addCount, res.added)
		}
		// 2. Verify shortest edit distance matches exact LCS length
		wantLCS := naiveLCSCount(a, b)
		if ctxCount != wantLCS {
			t.Fatalf("trial %d: context=%d, want optimal LCS=%d", trial, ctxCount, wantLCS)
		}
	}
}

func make2kDiffPair() (string, string) {
	a := make([]string, 2000)
	b := make([]string, 2000)
	for i := 0; i < 2000; i++ {
		line := fmt.Sprintf("func handler_%04d(ctx context.Context) error { return process(%d) }", i, i)
		a[i] = line
		b[i] = line
	}
	// Edits near start, middle, and end (so prefix/suffix trim leaves ~1,980 middle lines!)
	for _, idx := range []int{5, 100, 400, 900, 1200, 1600, 1985} {
		b[idx] = fmt.Sprintf("func handler_%04d_v2(ctx context.Context) error { return fast(%d) }", idx, idx)
	}
	return strings.Join(a, "\n") + "\n", strings.Join(b, "\n") + "\n"
}

func BenchmarkD8a_DiffNaiveLCS_2000Lines(b *testing.B) {
	oldS, newS := make2kDiffPair()
	a, c := artDiffSplit(oldS), artDiffSplit(newS)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		pre := 0
		for pre < len(a) && pre < len(c) && a[pre] == c[pre] {
			pre++
		}
		suf := 0
		for suf < len(a)-pre && suf < len(c)-pre && a[len(a)-1-suf] == c[len(c)-1-suf] {
			suf++
		}
		if naiveLCSCount(a[pre:len(a)-suf], c[pre:len(c)-suf]) == 0 {
			b.Fatal("empty lcs")
		}
	}
}

func BenchmarkD8b_DiffMyersInterned_2000Lines(b *testing.B) {
	oldS, newS := make2kDiffPair()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		r := artDiffLines(oldS, newS)
		if r.added != 7 || r.removed != 7 {
			b.Fatalf("unexpected diff counts: +%d -%d", r.added, r.removed)
		}
	}
}
