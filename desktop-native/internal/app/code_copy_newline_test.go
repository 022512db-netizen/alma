package app

// Copy code leaves the fence's last newline behind (after T3Code): a
// command pasted into a terminal waits for Return instead of running.

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestCodeCopyNoTrailingNewline(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	src := "Run:\n\n```sh\npnpm build\npnpm test\n```\n"
	view := func(c *ui.Context) {
		md := a.hdcMarkdown(a.palette(c))
		ui.Column(c).Fill().Padding(20).Children(func() { markdown.View(c, src, &md.reply) })
	}
	tt := ui.NewTester(view, 800, 400)
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("pnpm test") {
		t.Fatalf("code not shown: %v", tt.Texts())
	}
	if err := tt.Click("Copy code"); err != nil {
		t.Fatalf("%v; texts: %v", err, tt.Texts())
	}
	tt.Frame()
	if got, want := tt.Clipboard(), "pnpm build\npnpm test"; got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
}
