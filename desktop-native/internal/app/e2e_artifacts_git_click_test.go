//go:build e2e

package app

// Lifesign's report (2026-11-21): clicking a file in the Commit tab
// crashed Alma. Every file the tab lists is clicked here: the working
// tree's (staged, unstaged, untracked) and a commit's stat list.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestE2EArtifactsGitFileClicks(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	a.artSetTab(artTabDiff)
	a.artSetOpen(true)
	e.settle(t, "changes loaded", func() bool { return s.diff.loaded && !s.diff.busy })
	a.artSetTab(artTabCommit)
	e.settle(t, "git status", func() bool { return s.gitp.status != nil })
	e.settle(t, "history", func() bool { return len(s.gitp.commits) > 0 })
	// What an agent leaves in a workspace: a big single-page report, CRLF
	// Markdown, a minified line, a file under a new folder.
	var big strings.Builder
	big.WriteString("<!doctype html>\n<html><head><style>\nbody { font: 14px system-ui; }\n</style>\n<script>\nconst rows = `${1}`;\n</script></head><body>\n")
	for i := 0; i < 2600; i++ {
		big.WriteString("<tr><td class=\"c\">" + itoa(i) + "</td><td>\t中文 — ✓</td></tr>\n")
	}
	big.WriteString("</body></html>")
	ws := s.wsPath
	_ = os.MkdirAll(filepath.Join(ws, "reports", "deep"), 0o755)
	for name, body := range map[string]string{
		"index.html":               big.String(),
		"reports/deep/scope.html":  "<div>\n" + strings.Repeat("x", 300000) + "\n</div>",
		"notes/2026-11-21-plan.md": "# Plan\r\n\r\n- one\r\n- two\r\n```js\r\nlet a\r\n",
		"empty.txt":                "",
		"no-newline.txt":           "no newline at the end",
	} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(ws, name)), 0o755)
		if err := os.WriteFile(filepath.Join(ws, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.artGChanged(s)
	e.settle(t, "new files listed", func() bool { return tt.HasText("index.html") && tt.HasText("scope.html") })
	for _, f := range []string{"src/main.ts", "docs/notes.txt", "new-file.txt", "index.html", "reports/deep/scope.html",
		"notes/2026-11-21-plan.md", "empty.txt", "no-newline.txt"} {
		rs := tt.FindAll(f)
		t.Logf("%s at %v", f, rs)
		if len(rs) == 0 {
			t.Fatalf("no %s", f)
		}
		r := rs[len(rs)-1]
		// A message half typed in the commit box, an IME composition
		// still open: the click takes the box away with its focus.
		if f == "index.html" {
			if err := tt.Click("Commit message..."); err == nil {
				tt.Type("wip ")
				tt.Compose("tijiao", 6)
				e.idle(200 * time.Millisecond)
			}
		}
		// Hover long enough for the row's tooltip to show, as a person
		// does before clicking, then click: the row and its tooltip's
		// anchor go away with the click.
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		e.idle(1500 * time.Millisecond)
		shot(t, tt, "art-gclick-hover-"+artGSafe(f))
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		e.settle(t, "file diff "+f, func() bool { return s.gitp.selFile != nil && !s.gitp.fileBusy2 })
		e.idle(300 * time.Millisecond)
		if tt.HasText("Load diff") {
			if err := tt.Click("Load diff"); err != nil {
				t.Fatal(err)
			}
			e.idle(800 * time.Millisecond)
			tt.Scroll(1000, 500, 0, 3000)
			e.idle(500 * time.Millisecond)
		}
		shot(t, tt, "art-gclick-"+artGSafe(f))
		// The header's X, or the centered Close of an empty diff (the
		// lowest "Close" on screen).
		if s.gitp.fileDiff != "" && !tt.HasText("No changes") {
			tt.ClickAt(1259, 60)
		} else {
			cs := tt.FindAll("Close")
			low := cs[0]
			for _, r := range cs {
				if r.Y > low.Y {
					low = r
				}
			}
			tt.ClickAt(low.X+low.W/2, low.Y+low.H/2)
		}
		e.settle(t, "diff closed", func() bool { return s.gitp.selFile == nil })
	}
	for _, msg := range []string{"Add bye helper", "Initial commit"} {
		if err := tt.Click(msg); err != nil {
			t.Fatalf("click %s: %v", msg, err)
		}
		e.settle(t, "commit detail "+msg, func() bool { return s.gitp.detail != nil || s.gitp.detailErr })
		if s.gitp.detailErr {
			t.Fatalf("commit detail failed")
		}
		e.idle(300 * time.Millisecond)
		for _, f := range s.gitp.detailFiles {
			rs := tt.FindAll(f.path)
			t.Logf("%s at %v", f.path, rs)
			if len(rs) == 0 {
				t.Fatalf("no %s", f.path)
			}
			tt.ClickAt(rs[0].X+rs[0].W/2, rs[0].Y+rs[0].H/2)
			e.idle(300 * time.Millisecond)
		}
		shot(t, tt, "art-gclick-detail-"+artGSafe(msg))
		tt.ClickAt(1259, 60)
		e.settle(t, "detail closed", func() bool { return s.gitp.selCommit == "" })
	}
}

func artGSafe(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c == '/' || c == ' ' || c == '.' {
			b[i] = '-'
		}
	}
	return string(b)
}

// A panic in the Commit tab's file view is logged and the tab goes back
// to the list; the app keeps running.
func TestE2EArtifactsGitPanicBoundary(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	a.artSetTab(artTabDiff)
	a.artSetOpen(true)
	e.settle(t, "changes loaded", func() bool { return s.diff.loaded && !s.diff.busy })
	a.artSetTab(artTabCommit)
	e.settle(t, "git status", func() bool { return s.gitp.status != nil })
	panics := 0
	artGPanicHook = func(s *artState) {
		if s.gitp.selFile != nil {
			panics++
			var xs []int
			_ = xs[len(xs)] // index out of range, as a parser would
		}
	}
	defer func() { artGPanicHook = nil }()
	rs := tt.FindAll("src/main.ts")
	if len(rs) == 0 {
		t.Fatal("src/main.ts not listed")
	}
	r := rs[len(rs)-1]
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	e.settle(t, "back to the list", func() bool { return panics > 0 && s.gitp.selFile == nil && tt.HasText("new-file.txt") })
	shot(t, tt, "art-gclick-panic-boundary")
}
