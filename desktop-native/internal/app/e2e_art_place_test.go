//go:build e2e

package app

// A file opened again in the preview comes back where it was scrolled;
// another file opens at its top.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestE2EArtFilePlace(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	c1E2EOpenDock(t, e)
	for _, f := range []string{"long.ts", "other.ts"} {
		var b strings.Builder
		for i := 1; i <= 400; i++ {
			b.WriteString("export const " + f[:1] + itoa(i) + " = " + itoa(i) + ";\n")
		}
		if err := os.WriteFile(filepath.Join(e.ws, f), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	open := func(path string) {
		a.artSelectFile(s, path)
		e.wait(t, path, func() bool {
			v := &s.files.view
			return v.path == path && !v.loading && v.content != nil
		})
		e.idle(400 * time.Millisecond)
	}
	for _, wrap := range []bool{false, true} {
		s.files.wrap = wrap
		open("long.ts")
		r, ok := tt.Find("export const l3 = 3;")
		if !ok {
			t.Fatalf("wrap %v: no line 3", wrap)
		}
		tt.Scroll(r.X+20, r.Y, 0, 200*artCodeRow)
		e.idle(400 * time.Millisecond)
		mark := "export const l205 = 205;"
		if wrap {
			f, _ := s.files.wrapList.Visible()
			mark = "export const l" + itoa(f+3) + " = " + itoa(f+3) + ";"
		}
		if !tt.HasText(mark) {
			t.Fatalf("wrap %v: not scrolled to line 205", wrap)
		}
		open("other.ts")
		if !tt.HasText("export const o1 = 1;") {
			t.Fatalf("wrap %v: other.ts did not open at its top", wrap)
		}
		open("long.ts")
		if !tt.HasText(mark) {
			t.Fatalf("wrap %v: long.ts did not come back to %q", wrap, mark)
		}
		shot(t, tt, "art-place-"+map[bool]string{false: "code", true: "wrap"}[wrap])
		open("other.ts")
	}
}
