//go:build e2e

package app

// The artifacts dock's Terminal tab against a sandboxed server, step for
// step as art/term/term-ref.mjs drives Electron's.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

const (
	artTermCmd1 = "PROMPT='$ '; RPROMPT=''; clear"
	artTermCmd2 = `printf '\033[31mred\033[0m \033[1;32mbold green\033[0m \033[44mblue bg\033[0m \033[2mdim\033[0m \033[3mitalic\033[0m \033[4munder\033[0m \033[7minv\033[0m\n\033[38;5;208m208\033[0m \033[48;5;27m bg27 \033[0m \033[38;2;255;0;128mtrue\033[0m \033[1;34mbold blue\033[0m \033[90mgray\033[0m\n'; ls`
)

// artTermScreen is the visible text of ss, one line per row.
func artTermScreen(ss *artTermSession) string {
	if ss == nil || ss.vt == nil {
		return ""
	}
	top := ss.vt.ViewTop()
	return ss.vt.Text(top, 0, top+ss.vt.rows-1, ss.vt.cols)
}

// artTermWait is e.wait that shows the active session's screen on timeout.
func artTermWait(t *testing.T, e *artE2E, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			ss := e.a.artS().term.activeSession()
			st := ""
			if ss != nil {
				st = ss.status
			}
			as := e.a.artS()
			t.Fatalf("timed out waiting for %s; status %q (sessions %d loading %v creating %v autoDone %v ws %q ready %v visible %v), screen:\n%s",
				what, st, len(as.term.sessions), as.term.loading, as.term.creating, as.term.autoDone, as.wsID, e.a.artReady(), as.term.wasVisible, artTermScreen(ss))
		}
		select {
		case fn := <-e.p.ch:
			fn()
		case <-time.After(8 * time.Millisecond):
			e.tt.Frame()
		}
	}
	e.tt.Frame()
}

func TestE2EArtifactsTerm(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			// A steady cursor, as the reference sets it, so shots compare; set
			// before the app connects and reads the settings.
			if base := os.Getenv("ALMA_E2E_URL"); base != "" {
				if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{
					"terminal": map[string]any{"cursorBlink": false},
				}); err != nil {
					t.Fatal(err)
				}
			}
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return "term-" + artScheme(dark) + "-" + n }
			s := a.artS()
			artTermWait(t, e, "workspace bound", func() bool { return a.artReady() })
			artTermWait(t, e, "cursorBlink setting", func() bool { return !a.artTermSettingBool("cursorBlink", true) })
			a.artOpen(artTabTerminal)
			tt.Move(300, 500)
			artTermWait(t, e, "sessions loaded", func() bool { return !s.term.loading && s.term.threadID != "" })
			// A thread with no terminal starts one when the tab opens
			// (Discord: Lifesign), no Create Terminal click: once the
			// dock's content shows, after its open animation.
			e.idle(800 * time.Millisecond)
			artTermWait(t, e, "session connected", func() bool {
				ss := s.term.activeSession()
				return ss != nil && ss.status == artTermConnected && strings.HasSuffix(strings.TrimRight(artTermScreen(ss), " \n"), "%") // the prompt
			})
			ss := s.term.activeSession()
			if ss.name != "Terminal 1" {
				t.Fatalf("session name %q", ss.name)
			}
			// The connect lands in a posted update; a window would rebuild
			// on it (and send the size), the tester only on a Frame. With
			// the cursor steady nothing animates, so Advance alone may not
			// build one.
			tt.Frame()
			e.idle(2500 * time.Millisecond)
			if ss.sentCols != 50 || ss.sentRows != 49 {
				t.Fatalf("sent size %dx%d, want 50x49", ss.sentCols, ss.sentRows)
			}
			shot(t, tt, name("t2-new"))

			tt.ClickAt(1000, 400) // focus the grid, as clicking .xterm
			tt.Move(300, 500)
			tt.Type(artTermCmd1)
			tt.Key(0, ui.KeyEnter)
			artTermWait(t, e, "prompt set", func() bool { return strings.HasPrefix(artTermScreen(ss), "$ ") })
			tt.Type(artTermCmd2)
			tt.Key(0, ui.KeyEnter)
			artTermWait(t, e, "colors printed", func() bool {
				return strings.Contains(strings.TrimRight(artTermScreen(ss), " \n"), "package.json") && strings.HasSuffix(strings.TrimRight(artTermScreen(ss), " \n"), "\n$")
			})
			e.idle(1500 * time.Millisecond)
			shot(t, tt, name("t3-colors"))

			// Selection and copy: drag over "red bold" on the output row.
			cw, ch := s.term.metrics.cw, s.term.metrics.ch
			gx, gy := float32(864.3), float32(71.5)
			row := float32(6)
			tt.Press(gx+1, gy+row*ch+ch/2)
			tt.Move(gx+cw*8-1, gy+row*ch+ch/2)
			tt.Release(gx+cw*8-1, gy+row*ch+ch/2)
			tt.Command("copy")
			e.idle(100 * time.Millisecond)
			if got := tt.Clipboard(); got != "red bold" {
				t.Errorf("copied %q, want %q", got, "red bold")
			}
			// Paste goes to the shell; ctrl-U clears the line again.
			tt.SetClipboard("echo pasted")
			tt.Command("paste")
			artTermWait(t, e, "paste echoed", func() bool { return strings.Contains(artTermScreen(ss), "$ echo pasted") })
			tt.Key(ui.Ctrl, ui.KeyU)
			artTermWait(t, e, "ctrl-u", func() bool { return !strings.Contains(artTermScreen(ss), "echo pasted") })

			// A second session from "+", then back to the first.
			tt.ClickAt(942.7+22.75/2, 39+29.25/2)
			tt.Move(300, 500)
			artTermWait(t, e, "second session", func() bool {
				n := s.term.activeSession()
				return len(s.term.sessions) == 2 && n != nil && n != ss && n.status == artTermConnected && strings.HasSuffix(strings.TrimRight(artTermScreen(n), " \n"), "%")
			})
			if n := s.term.activeSession(); n.name != "Terminal 2" {
				t.Fatalf("second session name %q", n.name)
			}
			e.idle(2500 * time.Millisecond)
			shot(t, tt, name("t4-second"))
			second := s.term.activeSession()
			tt.ClickAt(895, 53) // Terminal 1's tab
			e.idle(300 * time.Millisecond)
			if s.term.activeSession() != ss {
				t.Fatal("tab click did not switch sessions")
			}
			if second.conn == nil || second.status != artTermConnected {
				t.Fatal("the hidden session dropped its socket")
			}

			// Scrollback: 200 lines, then the wheel scrolls back.
			tt.ClickAt(1000, 400)
			tt.Type("seq 1 200")
			tt.Key(0, ui.KeyEnter)
			artTermWait(t, e, "seq done", func() bool { return strings.Contains(artTermScreen(ss), "\n200\n") })
			e.idle(300 * time.Millisecond)
			tt.Wheel(1000, 400, 0, -150)
			e.idle(300 * time.Millisecond)
			if ss.vt.scroll == 0 {
				t.Fatal("wheel did not scroll the scrollback")
			}
			shot(t, tt, name("t5-scrolled"))
			tt.Type("x") // typing jumps back to the bottom
			e.idle(200 * time.Millisecond)
			if ss.vt.scroll != 0 {
				t.Fatalf("typing left the view scrolled by %d", ss.vt.scroll)
			}
			tt.Key(ui.Ctrl, ui.KeyU)

			// The alternate screen keeps the main buffer.
			tt.Type(`printf '\033[?1049h\033[2J\033[HALT SCREEN'; sleep 2; printf '\033[?1049l'`)
			tt.Key(0, ui.KeyEnter)
			artTermWait(t, e, "alt screen", func() bool { return ss.vt.Alt() && strings.HasPrefix(artTermScreen(ss), "ALT SCREEN") })
			shot(t, tt, name("t6-alt"))
			artTermWait(t, e, "alt screen left", func() bool { return !ss.vt.Alt() && strings.Contains(artTermScreen(ss), "200") })

			// Kill the active session: the other one becomes active.
			a.artTermKill(s, ss.id)
			artTermWait(t, e, "killed", func() bool { return len(s.term.sessions) == 1 && s.term.activeSession() == second })
		})
	}
}
