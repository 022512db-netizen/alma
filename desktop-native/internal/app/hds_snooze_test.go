package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestSnoozeCountdownFormatting(t *testing.T) {
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-5 * time.Second, "soon"},
		{400 * time.Millisecond, "1s"},
		{32 * time.Second, "32s"},
		{45 * time.Minute, "45m"},
		{2*time.Hour + 15*time.Minute, "2h 15m"},
		{3 * time.Hour, "3h"},
		{27 * time.Hour, "1d 3h"},
		{48 * time.Hour, "2d"},
	}
	for _, c := range cases {
		if got := snoozeCountdown(now.Add(c.d), now); got != c.want {
			t.Errorf("snoozeCountdown(+%v) = %q, want %q", c.d, got, c.want)
		}
	}
	if tick := snoozeNextTick(now.Add(45*time.Second), now); tick != time.Second {
		t.Errorf("tick <2m = %v, want 1s", tick)
	}
	if tick := snoozeNextTick(now.Add(15*time.Minute), now); tick != 15*time.Second {
		t.Errorf("tick >=2m = %v, want 15s", tick)
	}
}

func TestHdsSplitSnoozedAndMergeOrder(t *testing.T) {
	now := time.Now()
	nowMs := now.UnixMilli()
	later := now.Add(2 * time.Hour).UnixMilli()
	sooner := now.Add(20 * time.Minute).UnixMilli()

	list := []herdr.Conversation{
		{
			Tab:   herdr.Tab{ID: "t-later", WorkspaceID: "w1", Label: "Later"},
			Pane:  herdr.Pane{ID: "p-later", TabID: "t-later", WorkspaceID: "w1", Agent: "codex", AgentStatus: herdr.StatusBlocked, ScheduledResume: &herdr.PaneScheduledResume{SendAt: later, Text: "Continue", Reason: "usage_limit"}},
			Title: "Later",
		},
		{
			Tab:   herdr.Tab{ID: "t-work", WorkspaceID: "w1", Label: "Working"},
			Pane:  herdr.Pane{ID: "p-work", TabID: "t-work", WorkspaceID: "w1", Agent: "claude", AgentStatus: herdr.StatusWorking},
			Title: "Working",
		},
		{
			Tab:   herdr.Tab{ID: "t-soon", WorkspaceID: "w1", Label: "Sooner"},
			Pane:  herdr.Pane{ID: "p-soon", TabID: "t-soon", WorkspaceID: "w1", Agent: "codex", AgentStatus: herdr.StatusBlocked, ScheduledResume: &herdr.PaneScheduledResume{SendAt: sooner, Text: "Continue", Auto: true, Reason: "usage_limit"}},
			Title: "Sooner",
		},
	}

	snoozed, rest := hdsSplitSnoozed(list, nowMs)
	if len(snoozed) != 2 || len(rest) != 1 {
		t.Fatalf("split got snoozed=%d rest=%d, want 2 and 1", len(snoozed), len(rest))
	}
	if snoozed[0].Tab.ID != "t-soon" || snoozed[1].Tab.ID != "t-later" {
		t.Fatalf("snoozed order = [%s, %s], want soonest first", snoozed[0].Tab.ID, snoozed[1].Tab.ID)
	}
	if rest[0].Tab.ID != "t-work" {
		t.Fatalf("rest[0] = %s, want t-work", rest[0].Tab.ID)
	}

	// In merged sidebar order, snoozed agents sort after working agents, not at rank 0.
	merged := hdsMergeOrder(list)
	if len(merged) != 3 || merged[0].Lead.Tab.ID != "t-work" {
		t.Fatalf("merged order should place working agent ahead of snoozed blocked agents: got lead %s", merged[0].Lead.Tab.ID)
	}
}

func TestHdsSnoozedSectionRendersCountdown(t *testing.T) {
	a := &App{}
	p := theme.Light()
	now := time.Now()
	nowMs := now.UnixMilli()
	sendAt := now.Add(2*time.Hour + 15*time.Minute).UnixMilli()
	snoozed := []herdr.Conversation{
		{
			Tab:   herdr.Tab{ID: "t1", WorkspaceID: "w1", Label: "Refactor billing"},
			Pane:  herdr.Pane{ID: "hc:p1", TabID: "t1", WorkspaceID: "w1", Agent: "codex", AgentStatus: herdr.StatusBlocked, BlockedKind: "usage_limit", ScheduledResume: &herdr.PaneScheduledResume{SendAt: sendAt, Text: "Continue", Auto: true, Reason: "usage_limit"}},
			Title: "Refactor billing",
		},
	}
	sel := hdsSel{
		State: herdr.State{
			Snapshot: herdr.Snapshot{
				Workspaces: []herdr.Workspace{{ID: "w1", Label: "alma"}},
				Tabs:       []herdr.Tab{snoozed[0].Tab},
				Panes:      []herdr.Pane{snoozed[0].Pane},
			},
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(260).Children(func() {
			a.hdsSnoozedSection(c, p, sel, snoozed, true, "", nowMs)
		})
	}, 280, 200)
	tt.Frame()
	joined := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(joined, "Snoozed") || !strings.Contains(joined, "Refactor billing") || !strings.Contains(joined, "2h 15m") {
		t.Fatalf("snoozed section missing expected header/title/countdown: %s", joined)
	}
}
