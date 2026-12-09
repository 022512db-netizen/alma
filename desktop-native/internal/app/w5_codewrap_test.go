package app

// Prose blocks (markdown, text) wrap; a code block whose lines run past
// its edge shows the wrap toggle at rest, and the toggle wraps it
// (Discord: 莫扬Moyang).

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestW5CodeBlockWrap(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	a.applyMarkdownTheme(paletteLight)
	prose := strings.Repeat("这是一段很长的中文段落，用来检查代码块里的文字会不会被右边界截断。", 6)
	code := "x := []string{" + strings.Repeat(`"alpha", "beta", `, 20) + "}"
	run := func(src string) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(600).Height(500).Padding(20).Children(func() { markdown.View(c, src, &a.md) })
		}, 600, 500)
		for range 4 {
			tt.Frame()
		}
		return tt
	}

	tt := run("```markdown\n" + prose + "\n```\n")
	r, ok := tt.Find(prose)
	if !ok {
		t.Fatalf("prose not shown: %v", tt.Texts())
	}
	if r.X+r.W > 600 || r.H < 40 {
		t.Fatalf("the markdown block did not wrap: %+v", r)
	}
	if !tt.HasText("Don't wrap lines") {
		t.Fatalf("no wrap toggle on a wrapped block: %v", tt.Texts())
	}

	tt = run("```go\n" + code + "\n```\n")
	r0, _ := tt.Find(code)
	if err := tt.Click("Wrap lines"); err != nil {
		t.Fatalf("no wrap toggle on an overflowing block at rest: %v; %v", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	r, _ = tt.Find(code)
	if r.H <= r0.H {
		t.Fatalf("the toggle did not wrap the block: %+v", r)
	}
	if !tt.HasText("Don't wrap lines") {
		t.Fatalf("the toggle does not offer to unwrap: %v", tt.Texts())
	}

	tt = run("```go\nx := 1\n```\n")
	if tt.HasText("Wrap lines") {
		t.Fatalf("a block that fits shows the wrap toggle: %v", tt.Texts())
	}
}
