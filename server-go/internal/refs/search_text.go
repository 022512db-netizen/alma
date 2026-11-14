package refs

// B84: registry.ts's small text helpers the reference search ranks with —
// fuzzyScore, rankCandidates and clip — over UTF-16 units, as JS strings are.

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// jsLower is String.prototype.toLowerCase where Go's mapping agrees with JS
// (İ and final Σ are context- or length-changing in JS).
func jsLower(s string) (string, bool) {
	if strings.ContainsAny(s, "İΣ") {
		return "", false
	}
	return strings.Map(unicode.ToLower, s), true
}

func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func indexU(f, q []uint16) int {
	if len(q) == 0 {
		return 0
	}
outer:
	for i := 0; i+len(q) <= len(f); i++ {
		for j := range q {
			if f[i+j] != q[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}

func isCJKUnit(u uint16) bool { return u >= 0x3400 && u <= 0x9fff }

// splitSpace is s.split(/\s+/) over units without its empty words (every
// JS space is one BMP unit; fuzzyScore skips the empty ones).
func splitSpace(q []uint16) [][]uint16 {
	var out [][]uint16
	start := -1
	for i := 0; i <= len(q); i++ {
		sp := i == len(q) || (q[i] < 0xD800 || q[i] > 0xDFFF) && jsonx.IsJSSpace(rune(q[i]))
		if !sp && start < 0 {
			start = i
		} else if sp && start >= 0 {
			out = append(out, q[start:i])
			start = -1
		}
	}
	return out
}

// fuzzyScore is registry.ts's fuzzyScore. A field is a string or nil (a JS
// falsy value: skipped); anything else would throw in Node, so ok=false.
func fuzzyScore(query string, fields ...any) (float64, bool) {
	ql, ok := jsLower(jsonx.TrimJS(query))
	if !ok {
		return 0, false
	}
	if ql == "" {
		return 1, true
	}
	q := units(ql)
	var terms [][]uint16
	termsDone := false
	best := 0.0
	for index, raw := range fields {
		if !jsonx.Truthy(raw) {
			continue
		}
		rs, isStr := raw.(string)
		if !isStr {
			return 0, false
		}
		weight := 0.6
		if index == 0 {
			weight = 1
		} else if index == 1 {
			weight = 0.9
		}
		fl, ok := jsLower(rs)
		if !ok {
			return 0, false
		}
		f := units(fl)
		score := 0.0
		if idx := indexU(f, q); len(f) == len(q) && idx == 0 {
			score = 100
		} else if idx == 0 {
			score = 80
		} else if idx > 0 {
			score = 60 - float64(min(30, idx))
		} else {
			qi := 0
			for i := 0; i < len(f) && qi < len(q); i++ {
				if f[i] == q[qi] {
					qi++
				}
			}
			if qi == len(q) {
				score = 20
			}
		}
		if score == 0 {
			if !termsDone {
				termsDone = true
				for _, w := range splitSpace(q) {
					if len(w) == 0 {
						continue
					}
					cjk := false
					for _, u := range w {
						if isCJKUnit(u) {
							cjk = true
							break
						}
					}
					if cjk {
						if len(w) == 1 {
							terms = append(terms, w)
						}
						for i := 0; i+1 < len(w); i++ {
							terms = append(terms, w[i:i+2])
						}
					} else if len(w) >= 2 {
						terms = append(terms, w)
					}
				}
			}
			if len(terms) >= 2 {
				hits := 0
				for _, t := range terms {
					if indexU(f, t) >= 0 {
						hits++
					}
				}
				ratio := float64(hits) / float64(len(terms))
				if hits >= 2 || ratio >= 0.5 {
					score = 10 + 30*ratio
				}
			}
		}
		if s := score * weight; s > best {
			best = s
		}
	}
	return best, true
}

// candidate is a ReferenceCandidate under construction.
type candidate = *jsonx.Object

func scoreOf(c candidate) float64 {
	f, _ := c.Val("score").(float64)
	return f
}

// rankCandidates is registry.ts's rankCandidates.
func rankCandidates(items []candidate, limit int) []candidate {
	out := make([]candidate, 0, len(items))
	for _, c := range items {
		if scoreOf(c) > 0 {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return scoreOf(out[i]) > scoreOf(out[j]) })
	return head(out, limit)
}

func head[T any](s []T, n int) []T {
	if n < 0 {
		n = 0
	}
	if len(s) > n {
		return s[:n]
	}
	return s
}

// clip is registry.ts clip(text, max). text is a string or nil (JS text ||
// "" then); ok=false for a truthy non-string or a cut through a surrogate pair.
func clip(text any, max int) (string, bool) {
	s := ""
	if jsonx.Truthy(text) {
		var isStr bool
		if s, isStr = text.(string); !isStr {
			return "", false
		}
	}
	t := jsonx.TrimJS(collapseSpace(s))
	if len16(t) <= max {
		return t, true
	}
	h, cut := slice16(t, max-1)
	if cut {
		return "", false
	}
	return trimEndJS(h) + "…", true
}
