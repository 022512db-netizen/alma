package skills

import (
	"regexp"
	"strings"
	"testing"
)

// frontmatter is skillsManager.ts's match, the reference splitFrontmatter
// must agree with.
var frontmatter = regexp.MustCompile(`^---\n([\s\S]*?)\n---\n?([\s\S]*)$`)

func TestSplitFrontmatterMatchesRegexp(t *testing.T) {
	parts := []string{"---", "\n", "-", "--", "a", "name: x", "\n---", "---\n", " ", "\t", "é", "\n\n", "----", "\n---\n", "x---"}
	cases := []string{"", benchSkillMd(), "---\n---\n", "---\n\n---", "---\n\n---\n", "---\nname: a\n---", "---\nname: a\n---\nbody", "---\nname: a\n----\nbody\n---\nmore", "---\r\n", " ---\nname: a\n---\n"}
	// Every string of up to four parts, plus some longer ones.
	var walk func(prefix string, n int)
	walk = func(prefix string, n int) {
		cases = append(cases, prefix)
		if n == 0 {
			return
		}
		for _, p := range parts {
			walk(prefix+p, n-1)
		}
	}
	walk("", 4)
	walk("---\n", 3)
	for _, c := range cases {
		m := frontmatter.FindStringSubmatch(c)
		yaml, rest, ok := splitFrontmatter(c)
		if ok != (m != nil) || (ok && (yaml != m[1] || rest != m[2])) {
			t.Fatalf("%q: split (%q, %q, %v), regexp %q", c, yaml, rest, ok, m)
		}
	}
	if !strings.Contains(benchSkillMd(), "---") {
		t.Fatal("bench body has no ---")
	}
}
