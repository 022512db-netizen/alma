//go:build e2e

package app

// Select and quote in the git panel's diff (dq_diffquote.go), in a herdr
// chat's dock: lines picked out of a file's changes go to the pane's
// composer, to ask the agent to change them again.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestE2EDqDiffQuote(t *testing.T) {
	if os.Getenv("ALMA_E2E_URL") == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	for _, dark := range []bool{false, true} {
		scheme := artScheme(dark)
		t.Run(scheme, func(t *testing.T) {
			name := func(s string) string { return "dq-diff-quote-" + s + "-" + scheme }
			repo, err := filepath.EvalSymlinks(artSeedRepo(t)) // src/main.ts: lines 1 and 6 changed, unstaged
			if err != nil {
				t.Fatal(err)
			}
			hdcE2EFixture = func(fx *hdcFixture) {
				hdArtChat(fx, "p2", repo, "main", []any{
					map[string]any{"id": "u1", "kind": "user", "text": "Say goodbye too.", "time": "2026-12-03T09:00:00Z"},
					map[string]any{"id": "a1", "kind": "assistant", "text": "Done — `main` logs `bye(name)` now.", "time": "2026-12-03T09:01:00Z"},
				})
			}
			hdcE2ESnapshot = func(s string) string { return hdArtSnapshot(s, map[string]string{"p2": repo}) }
			hdcE2EDock = true
			t.Cleanup(func() { hdcE2EFixture, hdcE2ESnapshot, hdcE2EDock = nil, nil, false })

			e := hdcE2ESetup(t, dark)
			a, tt := e.a, e.tt
			e.cur = "p2"
			tt.Frame()
			e.until(t, "p2's transcript", func() bool { return tt.HasText("Say goodbye too.") })
			e.until(t, "the dock's rail", func() bool { return tt.HasText("Files") })
			if err := tt.Click("Files"); err != nil {
				t.Fatalf("%v; texts: %s", err, strings.Join(tt.Texts(), " | "))
			}
			s := a.artS()
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("dock: open=%v hd=%v binding=%v ws=%q err=%q owner=%q current=%q hdsOn=%v artOwner=%q", s.open, s.hd, s.binding, s.wsID, s.hdErr, s.threadID, a.current, a.hdsOn(), a.artOwner())
					if sel := a.hdcSelection(); sel != nil {
						t.Logf("dock: sel host=%q pane=%q cwd=%q", sel.HostID, sel.Pane.ID, sel.Pane.Cwd)
					} else {
						t.Logf("dock: no selection")
					}
				}
			})
			e.until(t, "p2's workspace", func() bool { return s.open && !s.binding && s.wsID != "" })
			a.artSetTab(artTabCommit)
			e.until(t, "git status", func() bool { return s.gitp.status != nil && tt.HasText("main.ts") })
			ch := api.ArtGitChange{Path: "src/main.ts", Status: "modified"}
			s.gitp.selFile, s.gitp.fileFor = &ch, ""
			e.until(t, "main.ts's diff", func() bool {
				return !s.gitp.fileBusy2 && tt.HasText("    console.log(msg, bye(name));")
			})
			e.idle(400 * time.Millisecond)
			d := a.hdQuoteDraft()
			if d == nil {
				t.Fatal("no herdr composer for the dock's owner")
			}
			quote := func() {
				t.Helper()
				if !a.tk.qPop.open {
					t.Fatal("no quote popup")
				}
				if !tt.HasText("Quote selection") {
					t.Fatalf("the popup has no Quote selection: %s", strings.Join(tt.Texts(), " | "))
				}
			}

			// An added line, a triple click: the file's line 6.
			line := e.find(t, "    console.log(msg, bye(name));")
			for i := 0; i < 3; i++ {
				tt.Press(line.X+60, line.Y+line.H/2)
				tt.Release(line.X+60, line.Y+line.H/2)
				e.idle(40 * time.Millisecond)
			}
			e.idle(500 * time.Millisecond)
			quote()
			if q := &a.tk.qPop; q.start != 6 || q.end != 6 || q.diff || q.path != "src/main.ts" {
				t.Errorf("popup %s L%d-%d diff=%v", q.path, q.start, q.end, q.diff)
			}
			shot(t, tt, name("1-line-popup"))
			if err := tt.Click("Quote selection"); err != nil {
				t.Fatal(err)
			}
			e.idle(600 * time.Millisecond)
			if q := d.quote; q == nil || q.filePath != "src/main.ts" || q.start != 6 || q.content != "    console.log(msg, bye(name));" {
				t.Fatalf("herdr composer quote %+v", d.quote)
			}
			if a.tk.quote != nil {
				t.Error("the quote went to Alma's composer, which the herdr page does not show")
			}
			shot(t, tt, name("2-line-card"))
			d.quote = nil
			e.idle(300 * time.Millisecond)

			// A drag over the change and its neighbours: the diff itself.
			from := e.find(t, "    const msg = greet(name);")
			to := e.find(t, "    return msg.length;")
			tt.Press(from.X+1, from.Y+from.H/2)
			for i := 1; i <= 6; i++ {
				f := float32(i) / 6
				tt.Move(from.X+1+(to.X+to.W-2-from.X-1)*f, from.Y+from.H/2+(to.Y-from.Y)*f)
				e.idle(16 * time.Millisecond)
			}
			tt.Release(to.X+to.W-2, to.Y+to.H/2)
			e.idle(500 * time.Millisecond)
			quote()
			want := "     const msg = greet(name);\n-    console.log(msg);\n+    console.log(msg, bye(name));\n     return msg.length;"
			if q := &a.tk.qPop; q.text != want || !q.diff || q.start != 5 || q.end != 7 {
				t.Errorf("popup %q L%d-%d diff=%v", q.text, q.start, q.end, q.diff)
			}
			shot(t, tt, name("3-diff-popup"))
			if err := tt.Click("Quote selection"); err != nil {
				t.Fatal(err)
			}
			e.idle(600 * time.Millisecond)
			if q := d.quote; q == nil || !q.diff || q.content != want {
				t.Fatalf("herdr composer quote %+v", d.quote)
			}
			if active, _ := tt.TextInputActive(); !active {
				t.Error("the composer did not take the focus")
			}
			shot(t, tt, name("4-diff-card"))
			if got := hdQuoteSend(d.quote, "Log it once."); !strings.Contains(got, "> -    console.log(msg);\n> +    console.log(msg, bye(name));") {
				t.Errorf("the agent would get %q", got)
			}
		})
	}
}
