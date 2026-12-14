package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func rectsOverlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// TestW5CodeBlockNoControlOverlap verifies that neither the language label nor
// the top-right wrap/copy buttons overlap the first line of code in both
// language-tagged and untagged code blocks (Discord: watsonldac).
func TestW5CodeBlockNoControlOverlap(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	a.applyMarkdownTheme(paletteDark)

	cmd := `ssh -T -o BatchMode=yes root@192.168.50.167 "docker exec -i -w /app/backend matcher python3 -m app.mcp_server.cli --help"`
	run := func(src string) *ui.Tester {
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(600).Height(500).Padding(20).Children(func() { markdown.View(c, src, &a.md) })
		}, 600, 500)
		for range 4 {
			tt.Frame()
		}
		return tt
	}

	// 1. Language-tagged overflowing block (powershell): language label and
	//    top-right wrap/copy controls sit in a row above line 1, both before
	//    and after toggling wrap.
	tt := run("```powershell\n" + cmd + "\n```\n")
	langRect, ok := tt.Find("powershell")
	if !ok {
		t.Fatalf("missing language label 'powershell': %v", tt.Texts())
	}
	codeRect, ok := tt.Find(cmd)
	if !ok {
		t.Fatalf("missing code line: %v", tt.Texts())
	}
	if langRect.Y+langRect.H > codeRect.Y+0.5 {
		t.Fatalf("language label %+v overlaps code %+v", langRect, codeRect)
	}

	// Hover block to reveal copy button alongside wrap button.
	tt.Move(codeRect.X+20, codeRect.Y+6)
	for range 4 {
		tt.Frame()
	}
	copyRect, ok := tt.Find("Copy code")
	if !ok {
		t.Fatalf("missing Copy code button: %v", tt.Texts())
	}
	if copyRect.Y+copyRect.H > codeRect.Y+0.5 || rectsOverlap(copyRect, codeRect) {
		t.Fatalf("Copy button %+v overlaps tagged code %+v", copyRect, codeRect)
	}
	wrapRect, ok := tt.Find("Wrap lines")
	if !ok {
		t.Fatalf("missing Wrap lines button on overflowing block: %v", tt.Texts())
	}
	if wrapRect.Y+wrapRect.H > codeRect.Y+0.5 || rectsOverlap(wrapRect, codeRect) {
		t.Fatalf("Wrap button %+v overlaps tagged code %+v", wrapRect, codeRect)
	}

	// Toggle wrap on: wrapped line 1 still sits below language, wrap, and copy controls.
	if err := tt.Click("Wrap lines"); err != nil {
		t.Fatalf("click Wrap lines: %v", err)
	}
	for range 4 {
		tt.Frame()
	}
	wrappedCode, _ := tt.Find(cmd)
	langAfter, _ := tt.Find("powershell")
	copyAfter, _ := tt.Find("Copy code")
	noWrapAfter, ok := tt.Find("Don't wrap lines")
	if !ok {
		t.Fatalf("missing Don't wrap lines after toggling wrap: %v", tt.Texts())
	}
	if langAfter.Y+langAfter.H > wrappedCode.Y+0.5 {
		t.Fatalf("language label %+v overlaps wrapped code %+v", langAfter, wrappedCode)
	}
	if copyAfter.Y+copyAfter.H > wrappedCode.Y+0.5 || rectsOverlap(copyAfter, wrappedCode) {
		t.Fatalf("Copy button %+v overlaps wrapped code %+v", copyAfter, wrappedCode)
	}
	if noWrapAfter.Y+noWrapAfter.H > wrappedCode.Y+0.5 || rectsOverlap(noWrapAfter, wrappedCode) {
		t.Fatalf("Don't wrap button %+v overlaps wrapped code %+v", noWrapAfter, wrappedCode)
	}

	// 2. Untagged block: no language header row, and wrapped text clears top-right controls.
	tt = run("```\n" + cmd + "\n```\n")
	if err := tt.Click("Wrap lines"); err != nil {
		t.Fatalf("plain block click Wrap lines: %v", err)
	}
	for range 4 {
		tt.Frame()
	}
	plainWrapped, ok := tt.Find(cmd)
	if !ok {
		t.Fatalf("plain wrapped code missing: %v", tt.Texts())
	}
	tt.Move(plainWrapped.X+20, plainWrapped.Y+6)
	for range 4 {
		tt.Frame()
	}
	plainCopy, _ := tt.Find("Copy code")
	plainNoWrap, _ := tt.Find("Don't wrap lines")
	if rectsOverlap(plainCopy, plainWrapped) {
		t.Fatalf("plain Copy button %+v overlaps wrapped code %+v", plainCopy, plainWrapped)
	}
	if rectsOverlap(plainNoWrap, plainWrapped) {
		t.Fatalf("plain Wrap button %+v overlaps wrapped code %+v", plainNoWrap, plainWrapped)
	}
}
