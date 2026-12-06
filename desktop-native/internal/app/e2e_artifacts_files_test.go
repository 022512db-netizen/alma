//go:build e2e

package app

// The dock's Files tab against the seeded workspace, in the reference's
// order (art-ref.mjs a3..a6c).

import (
	"image/color"
	"os"
	"testing"
	"time"
)

// artTreeRowAt is the center of the tree's i-th visible row.
func artTreeRowAt(i int) (float32, float32) {
	return 950, 68.25 + 22.75*float32(i) + 11.4
}

func TestE2EArtifactsFiles(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "art-" + artScheme(dark) + "-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			x, y := artRailButtonAt(0)
			tt.ClickAt(x, y)
			tt.Move(300, 500)
			e.idle(800 * time.Millisecond)
			e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("a3-files"))

			click := func(i int, what string) {
				x, y := artTreeRowAt(i)
				tt.ClickAt(x, y)
				tt.Move(300, 500)
				e.idle(300 * time.Millisecond)
			}
			click(1, "src")
			if !s.files.expanded["src"] {
				t.Fatal("src did not expand")
			}
			e.idle(500 * time.Millisecond)
			shot(t, tt, name("a3b-files-expanded"))

			open := func(i int, p, state string) {
				t.Helper()
				click(i, p)
				e.wait(t, p, func() bool {
					v := &s.files.view
					return v.path == p && !v.loading
				})
				e.idle(800 * time.Millisecond)
				if s.files.view.err != "" || s.files.view.missing {
					t.Fatalf("%s: err %q missing %v", p, s.files.view.err, s.files.view.missing)
				}
				shot(t, tt, name(state))
			}
			open(2, "src/main.ts", "a4-code")
			open(7, "README.md", "a5-markdown")
			open(4, "logo.png", "a6-image")
			open(6, "package.json", "a6b-json")

			hx, hy := artTreeRowAt(0)
			tt.Move(hx, hy)
			e.idle(400 * time.Millisecond)
			shot(t, tt, name("a6c-row-hover"))
			// Hovering the selected row (package.json) keeps its tint: it
			// used to take the plain rows' hover wash, so the selection
			// vanished under the pointer.
			rowBg := func(i int) color.RGBA {
				_, y := artTreeRowAt(i)
				return tt.Image().RGBAAt(1050*2, int(y*2))
			}
			plain := rowBg(0)
			sx, sy := artTreeRowAt(6)
			tt.Move(sx, sy)
			e.idle(400 * time.Millisecond)
			shot(t, tt, name("a6d-selected-row-hover"))
			if sel := rowBg(6); sel == plain {
				t.Fatalf("hovered selected row %v looks like a plain hovered row", sel)
			}

			// Markdown source + wrap, and the file watcher: an edit on disk
			// reloads the open file.
			open(7, "README.md", "a5b-markdown-again")
			s.files.mdCode = true
			e.idle(200 * time.Millisecond)
			shot(t, tt, name("a5c-markdown-code"))
			s.files.mdCode = false
			if err := os.WriteFile(e.ws+"/README.md", []byte("# Changed\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			e.wait(t, "watcher reload", func() bool {
				c := s.files.view.content
				return c != nil && c.Content == "# Changed\n"
			})
		})
	}
}
