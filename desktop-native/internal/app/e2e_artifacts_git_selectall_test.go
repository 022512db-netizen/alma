//go:build e2e

package app

// soulz (2026-11-26): the Commit tab's select-all checkbox leads each
// section's header, in the column of the files' checkboxes, as VS Code,
// GitHub Desktop and Fork have it, and shows all, none or some.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// artGBox is the checkbox among the boxes labeled s: the small square.
func artGBox(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	for _, r := range tt.FindAll(s) {
		if r.W < 16 && r.H < 16 {
			return r
		}
	}
	t.Fatalf("no checkbox labeled %q", s)
	return ui.Rect{}
}

func TestE2EArtifactsGitSelectAll(t *testing.T) {
	time.Local = time.UTC
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "art-" + artScheme(dark) + "-gsel-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			a.artSetTab(artTabDiff)
			a.artSetOpen(true)
			e.settle(t, "changes loaded", func() bool { return s.diff.loaded && !s.diff.busy })
			a.artSetTab(artTabCommit)
			e.settle(t, "git status", func() bool { return s.gitp.status != nil && len(s.gitp.status.Unstaged) == 2 })
			tt.Move(300, 500)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("0-split"))

			// Each header's checkbox sits over its rows' checkboxes.
			same := func(hdr, row string) {
				h, r := artGBox(t, tt, hdr), artGBox(t, tt, row)
				if d := h.X - r.X; d < -0.5 || d > 0.5 || h.W != r.W {
					t.Errorf("%q at %v, %q's checkbox at %v: not one column", hdr, h, row, r)
				}
			}
			same("Unselect all 1 files", "docs/notes.txt")
			same("Select all 2 files", "src/main.ts")
			same("Select all 2 files", "new-file.txt")
			// Some: a section whose files differ shows the minus.
			orig := s.gitp.status
			g := *orig
			g.Unstaged = append([]api.ArtGitChange(nil), g.Unstaged...)
			g.Unstaged[0].Staged = true
			s.gitp.status = &g
			tt.Move(300, 500)
			e.idle(500 * time.Millisecond)
			shot(t, tt, name("1-mixed"))
			if _, ok := tt.Find("Select all 2 files"); !ok {
				t.Fatalf("mixed section: no select-all")
			}
			s.gitp.status = orig
			e.idle(300 * time.Millisecond)

			// None → all: Changes' checkbox stages every file.
			r := artGBox(t, tt, "Select all 2 files")
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.settle(t, "all staged", func() bool {
				g := s.gitp.status
				return g != nil && len(g.Unstaged) == 0 && len(g.Staged) == 3 && !s.gitp.sectionBusy["unstaged"]
			})
			tt.Move(300, 500)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("2-all-staged"))

			// All → none: Staged's checkbox unstages them.
			r = artGBox(t, tt, "Unselect all 3 files")
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.settle(t, "all unstaged", func() bool {
				g := s.gitp.status
				return g != nil && len(g.Staged) == 0 && len(g.Unstaged) == 3 && !s.gitp.sectionBusy["staged"]
			})
			tt.Move(300, 500)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("3-none-staged"))
		})
	}
}
