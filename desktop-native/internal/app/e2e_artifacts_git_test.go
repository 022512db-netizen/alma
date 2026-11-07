//go:build e2e

package app

// The dock's Changes and Commit tabs against a sandboxed server and the
// artSeedRepo repository, as art-ref.mjs shoots a7-changes and a8-commit.

import (
	"testing"
	"time"
)

func TestE2EArtifactsGit(t *testing.T) {
	time.Local = time.UTC // the references run with timezoneId UTC
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "art-" + artScheme(dark) + "-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })

			a.artSetTab(artTabDiff)
			a.artSetOpen(true)
			e.settle(t, "changes loaded", func() bool { return s.diff.loaded && !s.diff.busy })
			tt.Move(300, 500)
			e.idle(1500 * time.Millisecond)
			shot(t, tt, name("a7-changes"))

			a.artSetTab(artTabCommit)
			e.settle(t, "git status", func() bool { return s.gitp.status != nil })
			e.settle(t, "history", func() bool { return len(s.gitp.commits) > 0 })
			tt.Move(300, 500)
			e.idle(1500 * time.Millisecond)
			shot(t, tt, name("a8-commit"))
			shot(t, tt, name("g0-commit"))

			// git-ref.mjs: hover main.ts's row, open its diff, close it,
			// open a commit's detail, close it, open the branch picker.
			tt.Move(928, 279)
			e.idle(500 * time.Millisecond)
			shot(t, tt, name("g1-row-hover"))
			tt.ClickAt(928, 279)
			e.settle(t, "file diff", func() bool { return s.gitp.selFile != nil && s.gitp.fileDiff != "" })
			tt.Move(300, 500)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("g2-file-diff"))
			tt.ClickAt(1259, 60) // the header's close (X)
			e.settle(t, "diff closed", func() bool { return s.gitp.selFile == nil })
			tt.Move(300, 500)
			e.idle(500 * time.Millisecond)
			tt.ClickAt(960, 385) // "Add bye helper"
			e.settle(t, "commit selected", func() bool { return s.gitp.selCommit != "" })
			e.settle(t, "commit detail", func() bool { return s.gitp.detail != nil || s.gitp.detailErr })
			if s.gitp.detailErr {
				t.Fatalf("commit detail failed to load")
			}
			tt.Move(300, 500)
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("g3-commit-detail"))
			tt.ClickAt(1259, 60)
			e.settle(t, "detail closed", func() bool { return s.gitp.selCommit == "" })
			tt.Move(300, 500)
			e.idle(500 * time.Millisecond)
			tt.ClickAt(907, 57) // the branch button
			e.settle(t, "branches", func() bool { return s.gitp.branchOpen && len(s.gitp.branches) > 0 })
			e.idle(1200 * time.Millisecond)
			shot(t, tt, name("g4-branches"))
		})
	}
}
