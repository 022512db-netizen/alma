// Package herdrsynth makes a synthetic herdr topology and its deltas, of
// the shape herdr-core sends /ws/herdr: many agents across workspaces, a
// few working, a working one's terminal title ticking about once a second.
// For perf measurements of the clients (cmd/herdrfeed, the app's idle
// tests); no real data.
package herdrsynth

import "fmt"

// Feed is the topology's size.
type Feed struct {
	Panes, Spaces, Working int
}

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Pane is pane i as it reads at tick: a working one's title turns its spinner.
func (f Feed) Pane(i, tick int) map[string]any {
	ws := i % f.Spaces
	status := "idle"
	title := fmt.Sprintf("Task %d: refactor the module and add tests", i)
	if i < f.Working {
		status = "working"
		title = spinner[(tick+i)%len(spinner)] + " " + title
	}
	agent := []string{"claude", "codex", "pi"}[i%3]
	return map[string]any{
		"pane_id": fmt.Sprintf("p%d", i), "terminal_id": fmt.Sprintf("t%d", i),
		"workspace_id": fmt.Sprintf("w%d", ws), "tab_id": fmt.Sprintf("b%d", i),
		"focused": false, "cwd": fmt.Sprintf("/home/dev/projects/repo%d", ws),
		"foreground_cwd": fmt.Sprintf("/home/dev/projects/repo%d", ws),
		"agent":          agent, "terminal_title": title, "terminal_title_stripped": fmt.Sprintf("Task %d: refactor the module and add tests", i),
		"agent_status":  status,
		"agent_session": map[string]any{"agent": agent, "kind": "id", "value": fmt.Sprintf("0000000-%04d", i)},
		"machine_id":    "m0", "last_active": int64(1797761400000) - int64(i)*60000,
		"turn_title": fmt.Sprintf("Refactor module %d", i), "permission_mode": "default",
	}
}

// Snapshot is the whole topology at tick 0.
func (f Feed) Snapshot() map[string]any {
	var wss, tabs, panes, layouts []any
	count := make([]int, f.Spaces)
	for i := 0; i < f.Panes; i++ {
		count[i%f.Spaces]++
	}
	for w := 0; w < f.Spaces; w++ {
		wss = append(wss, map[string]any{
			"workspace_id": fmt.Sprintf("w%d", w), "number": w + 1, "label": fmt.Sprintf("repo%d", w),
			"focused": w == 0, "pane_count": count[w], "tab_count": count[w], "agent_status": "idle",
			"folder": fmt.Sprintf("/home/dev/projects/repo%d", w), "git_repo": true,
			"worktree_setting": map[string]any{"on": false, "base": nil},
		})
	}
	for i := 0; i < f.Panes; i++ {
		ws := fmt.Sprintf("w%d", i%f.Spaces)
		tab := fmt.Sprintf("b%d", i)
		pid := fmt.Sprintf("p%d", i)
		tabs = append(tabs, map[string]any{"tab_id": tab, "workspace_id": ws, "number": i/f.Spaces + 1,
			"label": fmt.Sprintf("tab %d", i), "focused": false, "pane_count": 1, "agent_status": "idle"})
		panes = append(panes, f.Pane(i, 0))
		layouts = append(layouts, map[string]any{"workspace_id": ws, "tab_id": tab, "zoomed": false, "focused_pane_id": pid,
			"panes":  []any{map[string]any{"pane_id": pid, "focused": true, "rect": map[string]any{"x": 0, "y": 0, "width": 200, "height": 120}}},
			"splits": []any{}})
	}
	return map[string]any{"version": "herdr-core", "workspaces": wss, "tabs": tabs, "panes": panes, "layouts": layouts}
}

// Delta is the snapshot_delta numbered seq for tick: one working pane's
// title moved.
func (f Feed) Delta(seq, tick int) map[string]any {
	i := tick % max(min(f.Working, f.Panes), 1)
	return map[string]any{"type": "snapshot_delta", "seq": seq,
		"lists": map[string]any{"panes": map[string]any{"upsert": []any{f.Pane(i, tick)}}}}
}
