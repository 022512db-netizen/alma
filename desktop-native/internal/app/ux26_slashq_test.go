package app

import "testing"

func TestUX26SkillScore(t *testing.T) {
	cases := []struct {
		name, desc, q string
		want          int
	}{
		{"pdf-tools", "", "pdf", 0},
		{"pdf-tools", "", "pdftools", 1},
		{"pdf-tools", "", "skills:pdf", 0},
		{"web", "fetch pages", "fetch", 2},
		{"pdf-tools", "", "pt", 3},
		{"pdf-tools", "", "zz", -1},
		{"anything", "", "", 0},
	}
	for _, c := range cases {
		if got := ux26SkillScore(c.name, c.desc, c.q, c.q); got != c.want {
			t.Errorf("%s/%q = %d, want %d", c.name, c.q, got, c.want)
		}
	}
}
