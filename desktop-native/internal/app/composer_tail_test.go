package app

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// TestCmpTriggerTailsMatchWhole checks that the slash and reference
// triggers, run on the end of the text only, find what they find in all of
// it.
func TestCmpTriggerTailsMatchWhole(t *testing.T) {
	parts := []string{"a", "_", "é", "中", "/", "@", " ", "\n", "\t", "　", " ", "[", "\xff", "x/y", "@@"}
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		var b strings.Builder
		for n := r.Intn(12); n > 0; n-- {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		s := b.String()
		if got, want := cmpSlashTrigger.FindStringSubmatch(cmpSlashTail(s)), cmpSlashTrigger.FindStringSubmatch(s); !slices.Equal(got, want) {
			t.Fatalf("slash %q: tail %q, whole %q", s, got, want)
		}
		for _, loose := range []bool{false, true} {
			run, q, ok := cmpRefRun(s, loose)
			wrun, wq, wok := cmpRefRunWhole(s, loose)
			if run != wrun || q != wq || ok != wok {
				t.Fatalf("ref %q loose=%v: tail (%d %q %v), whole (%d %q %v)", s, loose, run, q, ok, wrun, wq, wok)
			}
		}
	}
}

// cmpRefRunWhole is cmpRefRun matching all of before.
func cmpRefRunWhole(before string, allowSpaces bool) (int, string, bool) {
	m := cmpRefStrict.FindStringSubmatchIndex(before)
	loose := false
	if m == nil && allowSpaces {
		m = cmpRefLoose.FindStringSubmatchIndex(before)
		loose = true
	}
	if m == nil {
		return 0, "", false
	}
	q := before[m[2]:m[3]]
	if strings.HasPrefix(q, "[") {
		return 0, "", false
	}
	if loose && (len([]rune(q)) > 64 || strings.Contains(q, "  ")) {
		return 0, "", false
	}
	return m[2] - 1, q, true
}
