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

// artDiffMaxCells caps the LCS table; past it the diff is all-removed
// then all-added around the common prefix and suffix.
const artDiffMaxCells = 4_000_000

// artDiffSplit is the jsdiff line split: "\r\n" kept as one break and a
// trailing newline not producing an empty last line.
func artDiffSplit(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// artDiffLines is computeLineDiff (jsdiff diffLines): an LCS line diff,
// removals of a hunk before its additions.
func artDiffLines(oldS, newS string) artDiffResult {
	a, b := artDiffSplit(oldS), artDiffSplit(newS)
	var r artDiffResult
	// common prefix and suffix
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	for _, l := range a[:pre] {
		r.lines = append(r.lines, artDiffLine{artGCtx, l})
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	n, m := len(ma), len(mb)
	if n*m > artDiffMaxCells || n == 0 || m == 0 {
		for _, l := range ma {
			r.lines = append(r.lines, artDiffLine{artGDel, l})
		}
		for _, l := range mb {
			r.lines = append(r.lines, artDiffLine{artGAdd, l})
		}
		r.removed += n
		r.added += m
	} else {
		// suffix LCS table: t[i][j] = LCS of ma[i:], mb[j:]
		w := m + 1
		t := make([]int32, (n+1)*w)
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if ma[i] == mb[j] {
					t[i*w+j] = t[(i+1)*w+j+1] + 1
				} else if x, y := t[(i+1)*w+j], t[i*w+j+1]; x >= y {
					t[i*w+j] = x
				} else {
					t[i*w+j] = y
				}
			}
		}
		var dels, adds []artDiffLine
		flush := func() {
			r.lines = append(r.lines, dels...)
			r.lines = append(r.lines, adds...)
			dels, adds = dels[:0], adds[:0]
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && ma[i] == mb[j]:
				flush()
				r.lines = append(r.lines, artDiffLine{artGCtx, ma[i]})
				i++
				j++
			case j >= m || (i < n && t[(i+1)*w+j] >= t[i*w+j+1]):
				dels = append(dels, artDiffLine{artGDel, ma[i]})
				r.removed++
				i++
			default:
				adds = append(adds, artDiffLine{artGAdd, mb[j]})
				r.added++
				j++
			}
		}
		flush()
	}
	for _, l := range a[len(a)-suf:] {
		r.lines = append(r.lines, artDiffLine{artGCtx, l})
	}
	return r
}
