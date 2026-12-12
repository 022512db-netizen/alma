package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// The outline lists the top-level headings with the slugs Anchor takes,
// a heading inside a quote numbering the repeats without being listed.
func TestOutline(t *testing.T) {
	d := parser.New(parser.Default)
	d.Set("# Plan\n\ntext\n\n> ## Setup\n\n## Setup\n\n### Run *it*\n\n```\n# not a heading\n```\n\nSetup\n---\n")
	got := Outline(d)
	want := []OutlineHeading{{Level: 1, Text: "Plan", Slug: "plan"}, {Level: 2, Text: "Setup", Slug: "setup-1"}, {Level: 3, Text: "Run it", Slug: "run-it"}, {Level: 2, Text: "Setup", Slug: "setup-2"}}
	if len(got) != len(want) {
		t.Fatalf("outline %+v", got)
	}
	st := newState()
	st.doc = d
	for i, w := range want {
		g := got[i]
		if g.Level != w.Level || g.Text != w.Text || g.Slug != w.Slug {
			t.Errorf("heading %d = %+v, want %+v", i, g, w)
		}
		if st.headingNamed(g.Slug) != g.Block {
			t.Errorf("%q reaches block %d, not %d", g.Slug, st.headingNamed(g.Slug), g.Block)
		}
	}
}
