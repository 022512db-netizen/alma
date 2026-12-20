package embedrun

import (
	"slices"
	"testing"
)

// unigramVocab takes what the []any decode took, entry for entry.
func TestUnigramVocab(t *testing.T) {
	v, s, err := unigramVocab([]byte(` [ ["<unk>", 0], ["▁a\"b", -1.5e2] ,["x",-3]] `))
	if err != nil || !slices.Equal(v, []string{"<unk>", "▁a\"b", "x"}) || !slices.Equal(s, []float64{0, -150, -3}) {
		t.Fatalf("%q %v %v", v, s, err)
	}
	for _, bad := range []string{
		``, `null`, `{}`, `[["a"]]`, `[["a", 1, 2]]`, `[[1, "a"]]`, `[["a", "1"]]`, `[["a", null]]`, `["a"]`, `[["a", 1]`,
	} {
		if _, _, err := unigramVocab([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}
