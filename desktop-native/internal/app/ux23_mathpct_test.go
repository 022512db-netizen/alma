package app

import (
	"slices"
	"testing"
)

// A % in a one-line formula is the percent sign a model forgot to escape;
// a % with a line after it is still a comment.
func TestUx23MathPercent(t *testing.T) {
	if got := mathTokens(`50%`); !slices.Equal(got, []string{"5", "0", `\%`}) {
		t.Fatalf("50%% = %q", got)
	}
	if got := mathTokens(`p = 5% \times n`); !slices.Contains(got, `\times`) || !slices.Contains(got, `\%`) {
		t.Fatalf("the rest of the formula was eaten: %q", got)
	}
	if got := mathTokens("a % note\nb"); slices.Contains(got, `\%`) || !slices.Contains(got, "b") || slices.Contains(got, "n") {
		t.Fatalf("a comment line: %q", got)
	}
	if _, ok := mathParse(`\frac{x}{2}%`); !ok {
		t.Fatal("a formula ending in % does not parse")
	}
}
