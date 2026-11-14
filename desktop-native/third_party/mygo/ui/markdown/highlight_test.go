package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHighlightPieces(t *testing.T) {
	red := ui.RGBA(255, 0, 0, 1)
	ps := []piece{
		{link: -1, spans: []ui.Span{{Text: "hello "}, {Text: "wor", Weight: 700}}},
		{link: 0, spans: []ui.Span{{Text: "ld here"}}},
	}
	got := highlightPieces(ps, []Highlight{{Start: 1, End: 3, Background: red}, {Start: 6, End: 11, Background: red}})
	var texts []string
	var marked []string
	for _, pc := range got {
		for _, sp := range pc.spans {
			texts = append(texts, sp.Text)
			if sp.Background == red {
				marked = append(marked, sp.Text)
			}
		}
	}
	want := []string{"h", "el", "lo ", "wor", "ld", " here"}
	if len(texts) != len(want) {
		t.Fatalf("spans = %q", texts)
	}
	for i := range want {
		if texts[i] != want[i] {
			t.Fatalf("spans = %q", texts)
		}
	}
	if len(marked) != 3 || marked[0] != "el" || marked[1] != "wor" || marked[2] != "ld" {
		t.Fatalf("marked = %q", marked)
	}
	if got[0].spans[3].Weight != 700 || got[1].link != 0 {
		t.Fatal("lost the style or the link")
	}
	if ps[0].spans[0].Text != "hello " || len(ps[0].spans) != 2 {
		t.Fatal("changed the cached pieces")
	}
}
