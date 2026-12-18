package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The card under a queued first message is a timeline: each done step
// keeps how long it took, the one in hand has none yet, and a failure keeps
// the steps with the failing one last.
func TestHdsWtTimeline(t *testing.T) {
	for _, dark := range []bool{true, false} {
		p := theme.Light()
		name := "light"
		if dark {
			p, name = theme.Dark(), "dark"
		}
		a := New()
		t0 := time.Now().Add(-3 * time.Second)
		cr := &hdsCreating{busy: true, worktree: true, started: t0}
		cr.ws.Worktree.Base = "main"
		pane := herdr.ChatPane{ID: "~wt-x", Agent: "claude"}
		const W, H = 640, 320
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Width(W).Height(H).Padding(24).Background(p.Background).Children(func() {
				a.hdsLazyCard(c, p, cr, pane)
			})
		}, W, H)
		tt.SetScale(2)
		add := func(step, detail string, at time.Duration) {
			cr.log = append(cr.log, hdsWtLine{WorktreeStep: herdr.WorktreeStep{Step: step, Detail: detail}, at: t0.Add(at)})
			tt.Frame()
			tt.Advance(400 * time.Millisecond)
			tt.Frame()
		}
		add("repo", "alma", 0)
		add("fetch", "origin", 300*time.Millisecond)
		add("base", "main", 1500*time.Millisecond)
		add("dir", "~/dev/wt/alma-claude-3f2a", 1800*time.Millisecond)
		add("branch", "claude/3f2a", 2150*time.Millisecond)
		add("open", "", 2550*time.Millisecond)
		add("agent", "Claude", 2950*time.Millisecond)
		for _, s := range []string{"Starting Claude…", "From main", "Checking repository alma", "Starting Claude", "0.3s", "1.2s", "0.4s"} {
			if !tt.HasText(s) {
				t.Fatalf("%s: no %q in %q", name, s, tt.Texts())
			}
		}
		if n := countText(tt.Texts(), "s"); n != 6 {
			t.Errorf("%s: %d durations, want 6 (none on the step in hand): %q", name, n, tt.Texts())
		}
		hdsWtShot(t, tt, "timeline-"+name)

		cr.busy, cr.err = false, "fatal: a branch named 'claude/3f2a' already exists"
		cr.log = cr.log[:5]
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		for _, s := range []string{"Couldn't create the worktree", "Checking out branch claude/3f2a", "Try again", "Open without worktree"} {
			if !tt.HasText(s) {
				t.Fatalf("%s failed: no %q in %q", name, s, tt.Texts())
			}
		}
		hdsWtShot(t, tt, "timeline-failed-"+name)
	}
}

// countText counts the texts that are a step's duration: digits, a point,
// a digit, then the suffix.
func countText(texts []string, suffix string) int {
	n := 0
	for _, s := range texts {
		if len(s) >= 4 && s[len(s)-len(suffix):] == suffix && s[len(s)-3] == '.' && s[0] >= '0' && s[0] <= '9' {
			n++
		}
	}
	return n
}

func TestHdsWtStepDur(t *testing.T) {
	for d, want := range map[time.Duration]string{
		340 * time.Millisecond:   "0.3s",
		12345 * time.Millisecond: "12.3s",
		75 * time.Second:         "1m 15s",
	} {
		if got := hdsWtStepDur(d); got != want {
			t.Errorf("hdsWtStepDur(%v) = %q, want %q", d, got, want)
		}
	}
}
