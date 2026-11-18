package app

import "testing"

// After T3Code #29802: typed straight quotes find a reply's curly ones.
func TestFindRangesFoldsQuotes(t *testing.T) {
	for _, c := range []struct {
		text, q string
		want    [][2]int
	}{
		{"I don’t know", "don't", [][2]int{{2, 7}}},
		{"say “Hi”", `"hi"`, [][2]int{{4, 8}}},
		{"it's", "it’s", [][2]int{{0, 4}}},
		{"Don't", "DON'T", [][2]int{{0, 5}}},
		{"dont", "don't", nil},
	} {
		got := findRanges(c.text, c.q)
		if len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) {
			t.Errorf("findRanges(%q, %q) = %v, want %v", c.text, c.q, got, c.want)
		}
	}
}
