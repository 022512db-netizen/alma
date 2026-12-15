//go:build e2e

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hdcPermissionScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "permission-screens", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// hdcPromptSetup shows screen on p2, its agent waiting for an answer,
// with the herdr sidebar: the whole window.
func hdcPromptSetup(t *testing.T, dark bool, screen string) *hdcE2E {
	t.Helper()
	hdcE2EFixture = func(fx *hdcFixture) {
		fx.Screens["p2"] = screen
		for i := range fx.Snapshot.Panes {
			if fx.Snapshot.Panes[i].PaneID == "p2" {
				fx.Snapshot.Panes[i].Status = "blocked"
			}
		}
	}
	hdcE2ESnapshot = func(s string) string {
		s = strings.ReplaceAll(s, `"agent_status": "idle"`, `"agent_status": "blocked"`)
		return strings.ReplaceAll(s, `"agent_status":"idle"`, `"agent_status":"blocked"`)
	}
	t.Cleanup(func() { hdcE2EFixture, hdcE2ESnapshot = nil, nil })
	e := hdcE2ESetup(t, dark)
	e.cur = "p2"
	e.tt.Frame()
	return e
}

func hdcHasTextPart(texts []string, part string) bool {
	for _, s := range texts {
		if strings.Contains(s, part) {
			return true
		}
	}
	return false
}

// The 2026-11-30 report: a heredoc taller than the pane, its title off the
// top of the screen; the card showed "Do you want to proceed?" alone. Now
// it shows the command (folded at 12 rows, all of it on "Show all"), the
// note and the keys line.
func TestE2EHdcPromptClipped(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := map[bool]string{false: "light", true: "dark"}[dark]
		t.Run(scheme, func(t *testing.T) {
			e := hdcPromptSetup(t, dark, hdcPermissionScreen(t, "screenshot-2026-11-30-112x33.txt"))
			tt := e.tt
			e.until(t, "prompt banner", func() bool { return tt.HasText("Do you want to proceed?") })
			e.until(t, "the command", func() bool { return hdcHasTextPart(tt.Texts(), "cat > /tmp/") || hdcHasTextPart(tt.Texts(), "⋯") })
			for _, want := range []string{
				"Command",
				"Claude Code can't be sure it read this command the way the shell will, so it can't rule out a dangerous removal. Read the command, and don't go ahead if you can't tell what it does.",
				"Esc to cancel · Tab to amend · ctrl+x ctrl+k twice to stop background agents",
			} {
				if !tt.HasText(want) {
					t.Fatalf("%q not shown; texts: %q", want, tt.Texts())
				}
			}
			tt.Move(640, 5)
			e.idle(900 * time.Millisecond)
			shot(t, tt, "promptctx-collapsed-"+scheme)
			var all string
			for _, s := range tt.Texts() {
				if strings.HasPrefix(s, "Show all ") {
					all = s
				}
			}
			if all == "" {
				t.Fatalf("no Show all; texts: %q", tt.Texts())
			}
			r := e.find(t, all)
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			e.idle(900 * time.Millisecond)
			if !tt.HasText("Show less") || !hdcHasTextPart(tt.Texts(), `grep -n "^  const draw = () => {" internal/gui/assets/app.js | awk -F: '$1>11700'`) {
				t.Fatalf("expanded; texts: %q", tt.Texts())
			}
			tt.Move(640, 5)
			e.idle(600 * time.Millisecond)
			shot(t, tt, "promptctx-expanded-"+scheme)
		})
	}
}

// The whole panel on screen: title, detail, the command, the note.
func TestE2EHdcPromptWholePanel(t *testing.T) {
	e := hdcPromptSetup(t, false, hdcPermissionScreen(t, "heredoc-full-120x75.ansi"))
	tt := e.tt
	e.until(t, "prompt banner", func() bool { return tt.HasText("Bash command") })
	for _, want := range []string{"Run the cmd.txt script verbatim", "This command requires approval", "Esc to cancel · Tab to amend"} {
		if !tt.HasText(want) {
			t.Fatalf("%q not shown; texts: %q", want, tt.Texts())
		}
	}
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "promptctx-whole-light")
}

// Rows that read as no panel: the screen's own, in a box.
func TestE2EHdcPromptRaw(t *testing.T) {
	e := hdcPromptSetup(t, false, "──────────────────────────────\n Quick safety check: do you trust\n this folder?\n\n   Security guide\n\n Trust it?\n ❯ 1. Yes\n   2. No")
	tt := e.tt
	e.until(t, "prompt banner", func() bool { return tt.HasText("Trust it?") })
	if !hdcHasTextPart(tt.Texts(), "Security guide") {
		t.Fatalf("raw rows not shown; texts: %q", tt.Texts())
	}
	tt.Move(640, 5)
	e.idle(900 * time.Millisecond)
	shot(t, tt, "promptctx-raw-light")
}

func hdcOmpApprovalScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "omp-approval-screens", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// omp's boxed tool-approval dialog (e.g. "╭─ Allow tool: bash ──╮"): must show
// the clean header, extracted command, choices, and hints without box borders or
// transcript bleed from above.
func TestE2EHdcPromptOmpApproval(t *testing.T) {
	for _, dark := range []bool{false, true} {
		scheme := map[bool]string{false: "light", true: "dark"}[dark]
		t.Run(scheme, func(t *testing.T) {
			e := hdcPromptSetup(t, dark, hdcOmpApprovalScreen(t, "bash-screenshot.txt"))
			tt := e.tt
			e.until(t, "omp approval banner", func() bool { return tt.HasText("Allow tool: bash") })
			for _, want := range []string{
				"Allow tool: bash",
				"Command",
				`git log -n 15 --oneline; echo "---"; ls -la`,
				"Approve",
				"Approve bash for this session",
				"Deny",
				"↑/↓ choose · ⏎ select · ⌃⏎/⌃Q approve · ⎋ deny · ⌃O details · type to deny and steer",
			} {
				if !tt.HasText(want) {
					t.Fatalf("%q not shown; texts: %q", want, tt.Texts())
				}
			}
			for _, bad := range []string{"╭", "╰", "├", "│", "SHADOW:", "Checking recent git"} {
				if hdcHasTextPart(tt.Texts(), bad) {
					t.Fatalf("garbled fragment %q leaked into prompt card; texts: %q", bad, tt.Texts())
				}
			}
			tt.Move(640, 5)
			e.idle(900 * time.Millisecond)
			shot(t, tt, "promptctx-omp-approval-"+scheme)
		})
	}
}
