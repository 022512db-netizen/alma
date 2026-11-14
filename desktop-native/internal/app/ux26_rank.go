package app

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Search that forgives: "tcd" finds t3code, and the best match comes
// first, so Enter takes what the user meant. The tiers, after T3Code's
// folder search (#26376): exact, prefix, a word's start, anywhere, then
// the letters in order with gaps. Within a tier, earlier and tighter wins.

// ux26Score is how well q (lower case) matches v; -1 when it doesn't.
func ux26Score(v, q string) int {
	v = strings.ToLower(v)
	if q == "" {
		return 0
	}
	switch {
	case v == q:
		return 0
	case strings.HasPrefix(v, q):
		return 1000 + min(utf8.RuneCountInString(v), 999)
	}
	if i := strings.Index(v, q); i >= 0 {
		for j := i; j >= 0; j = ux26NextIndex(v, q, j) {
			if j > 0 && strings.ContainsRune(" -_./", rune(v[j-1])) {
				return 2000 + min(j, 999)
			}
		}
		return 3000 + min(i, 999)
	}
	// the letters in order: the span they cover, then where it starts
	qr := []rune(q)
	start, k, pos := -1, 0, 0
	for _, r := range v {
		if r == qr[k] {
			if start < 0 {
				start = pos
			}
			if k++; k == len(qr) {
				return 4000 + min((pos-start)*10+start, 999) // tighter, then earlier
			}
		}
		pos++
	}
	return -1
}

func ux26NextIndex(v, q string, after int) int {
	if after+1 >= len(v) {
		return -1
	}
	if i := strings.Index(v[after+1:], q); i >= 0 {
		return after + 1 + i
	}
	return -1
}

// ux26WsFilter is the project picker's search: by name, else by path
// (a tier below), best first; the list's order when q is empty.
func ux26WsFilter(l []api.CmpWorkspace, q string) []api.CmpWorkspace {
	if q == "" {
		return l
	}
	type hit struct {
		ws    api.CmpWorkspace
		score int
	}
	var hits []hit
	for _, ws := range l {
		s := ux26Score(ws.Name, q)
		if s < 0 {
			if p := ux26Score(ws.Path, q); p >= 0 && p < 4000 { // a path only as a substring: its letters are everywhere
				s = 5000 + p
			}
		}
		if s >= 0 {
			hits = append(hits, hit{ws, s})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score < hits[j].score })
	out := make([]api.CmpWorkspace, len(hits))
	for i, h := range hits {
		out[i] = h.ws
	}
	return out
}
