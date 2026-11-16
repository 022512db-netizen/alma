package app

import (
	"strings"
	"testing"
)

func TestHdcLinkFilePaths(t *testing.T) {
	old := hdcIsFile
	hdcIsFile = func(p string) bool {
		return p == "/w/src/pages/Chat.tsx" || p == "/w/go.mod" || p == "/h/notes.md" || p == "/abs/x.go"
	}
	t.Cleanup(func() { hdcIsFile = old })
	in := "See `src/pages/Chat.tsx:42` and `go.mod`, not `isTurnTransition` or `missing.ts`.\n" +
		"```\n`src/pages/Chat.tsx`\n```\n`~/notes.md` `/abs/x.go:3:9`"
	out, missed := hdcLinkFilePaths(in, "/w", "/h")
	for _, want := range []string{
		"[`src/pages/Chat.tsx:42`](<alma-file:src%2Fpages%2FChat.tsx:42>)",
		"[`go.mod`](<alma-file:go.mod>)",
		"not `isTurnTransition` or `missing.ts`",
		"```\n`src/pages/Chat.tsx`\n```", // a code block stays
		"[`~/notes.md`](<alma-file:~%2Fnotes.md>)",
		"[`/abs/x.go:3:9`](<alma-file:%2Fabs%2Fx.go:3:9>)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if !missed {
		t.Errorf("missing.ts named no file: missed should be set")
	}
	for _, c := range []struct {
		link      string
		abs       string
		line, col int
	}{
		{"alma-file:src%2Fpages%2FChat.tsx:42", "/w/src/pages/Chat.tsx", 42, 0},
		{"src/pages/Chat.tsx#L42", "/w/src/pages/Chat.tsx", 42, 0},
		{"src/pages/Chat.tsx#L42-L50", "/w/src/pages/Chat.tsx", 42, 0},
		{"/abs/x.go:3:9", "/abs/x.go", 3, 9},
		{"file:///abs/x.go", "/abs/x.go", 0, 0},
		{"https://example.com/go.mod", "", 0, 0},
		{"#heading", "", 0, 0},
		{"nope.ts", "", 0, 0},
	} {
		abs, line, col := hdcFileLinkPath(c.link, "/w", "/h")
		if abs != c.abs || line != c.line || col != c.col {
			t.Errorf("%s: %q %d %d; want %q %d %d", c.link, abs, line, col, c.abs, c.line, c.col)
		}
	}
}
