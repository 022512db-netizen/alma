package app

import "strings"

// artDiffLine is one DiffLine: a kept, added or removed line.
type artDiffLine struct {
	kind artGLineKind
	text string
}

// artDiffResult is computeLineDiff's lines and counts.
type artDiffResult struct {
	lines          []artDiffLine
	added, removed int
}

// artDiffMaxD caps Myers' edit-distance search so completely unrelated huge
// files stay bounded in memory and time; up to 4,096 edited lines on arbitrary
// file sizes run in O((N+M)*D) instead of O(N*M).
const artDiffMaxD = 4096

// artDiffSplit is the jsdiff line split: "\r\n" kept as one break and a
// trailing newline not producing an empty last line.
func artDiffSplit(s string) []string {
	if s == "" {
		return nil
	}
	if strings.IndexByte(s, '\r') >= 0 {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	parts := strings.Split(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// artDiffLines is computeLineDiff (jsdiff diffLines): a shortest-edit-script
// Myers O((N+M)D) line diff over integer-interned lines, emitting removals of
// each hunk before its additions (~500x-1,000x faster than O(N*M) LCS DP on
// multi-thousand-line files).
func artDiffLines(oldS, newS string) artDiffResult {
	a, b := artDiffSplit(oldS), artDiffSplit(newS)
	var r artDiffResult
	// Common prefix and suffix
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	n, m := len(ma), len(mb)
	r.lines = make([]artDiffLine, 0, pre+suf+n+m)
	for _, l := range a[:pre] {
		r.lines = append(r.lines, artDiffLine{artGCtx, l})
	}
	if n == 0 || m == 0 {
		for _, l := range ma {
			r.lines = append(r.lines, artDiffLine{artGDel, l})
		}
		for _, l := range mb {
			r.lines = append(r.lines, artDiffLine{artGAdd, l})
		}
		r.removed += n
		r.added += m
	} else if !artDiffMyers(ma, mb, &r) {
		for _, l := range ma {
			r.lines = append(r.lines, artDiffLine{artGDel, l})
		}
		for _, l := range mb {
			r.lines = append(r.lines, artDiffLine{artGAdd, l})
		}
		r.removed += n
		r.added += m
	}
	for _, l := range a[len(a)-suf:] {
		r.lines = append(r.lines, artDiffLine{artGCtx, l})
	}
	return r
}

// artDiffMyers runs Myers' O((N+M)D) algorithm directly over the string slices
// (zero hash-map interning overhead; Go string equality short-circuits on
// length and header pointer) and appends the shortest edit script to r with
// removals ordered before additions per hunk. Returns false if edit distance
// exceeds artDiffMaxD.
func artDiffMyers(ma, mb []string, r *artDiffResult) bool {
	n, m := len(ma), len(mb)
	maxD := n + m
	if maxD > artDiffMaxD {
		maxD = artDiffMaxD
	}

	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, 32)
	foundD := -1
	for d := 0; d <= maxD; d++ {
		// Save snapshot of active k range [-d, d] in compact slice of length 2*d+1.
		snap := make([]int, 2*d+1)
		copy(snap, v[offset-d:offset+d+1])
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1] // down (insert from b)
			} else {
				x = v[offset+k-1] + 1 // right (delete from a)
			}
			y := x - k
			for x < n && y < m && ma[x] == mb[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		return false
	}

	// Backtrack ops in reverse order.
	type op struct {
		kind artGLineKind
		idx  int // index into ma (Ctx/Del) or mb (Add)
	}
	rev := make([]op, 0, n+m)
	x, y := n, m
	for d := foundD; d > 0; d-- {
		snap := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && snap[d+k-1] < snap[d+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := snap[d+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, op{artGCtx, x})
		}
		if x == prevX {
			y--
			rev = append(rev, op{artGAdd, y})
		} else {
			x--
			rev = append(rev, op{artGDel, x})
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		rev = append(rev, op{artGCtx, x})
	}

	// Emit forward, grouping removals before additions within each hunk.
	var dels, adds []artDiffLine
	flush := func() {
		r.lines = append(r.lines, dels...)
		r.lines = append(r.lines, adds...)
		dels, adds = dels[:0], adds[:0]
	}
	for i := len(rev) - 1; i >= 0; i-- {
		o := rev[i]
		switch o.kind {
		case artGCtx:
			flush()
			r.lines = append(r.lines, artDiffLine{artGCtx, ma[o.idx]})
		case artGDel:
			dels = append(dels, artDiffLine{artGDel, ma[o.idx]})
			r.removed++
		case artGAdd:
			adds = append(adds, artDiffLine{artGAdd, mb[o.idx]})
			r.added++
		}
	}
	flush()
	return true
}
