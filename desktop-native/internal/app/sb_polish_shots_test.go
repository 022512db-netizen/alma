package app

import (
	"encoding/json"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestSbPolishShots draws the Simple, GTD and Project sidebars with an open
// chat, light and dark (ALMA_SBP_SHOTS saves them). The open row's card
// keeps its ring on both sides (2026-12-01: "左右的border都被裁了"), and
// the GTD list reads as calmly as the others ("GTD mode 的sidebar看起来
// 好粗糙好简陋").
func TestSbPolishShots(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339)
	meta := func(status string, labels ...string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"gtdStatus": status, "labelIds": labels})
		return b
	}
	type th struct {
		title, status string
		fav           bool
		labels        []string
		ws            string
	}
	rows := []th{
		{"35新加坡元汇率换算", "inbox", true, nil, "p1"},
		{"Fix the hero animation", "inbox", false, []string{"l1"}, "p1"},
		{"Ship pricing page", "todo", true, nil, "p2"},
		{"Cart totals round wrong", "in_progress", false, []string{"l1"}, "p2"},
		{"Dark mode tokens", "in_progress", false, nil, ""},
		{"Release notes", "inbox", true, nil, ""},
		{"Backup cron", "inbox", false, nil, "p1"},
	}
	for _, mode := range []string{"simple", "gtd", "project"} {
		a, _ := liveApp()
		a.settingsTree = map[string]any{}
		a.sidebarMode = mode
		a.sbInit()
		ws := func(id, name, path string) api.Workspace {
			return api.Workspace{ID: id, Name: name, Path: path, ShowInList: true, CreatedAt: now}
		}
		a.sb.workspaces = []api.Workspace{ws("p1", "aurora", "/src/aurora"), ws("p2", "mango-shop", "/src/mango")}
		a.sb.lp.labels.list = []api.UISThreadLabel{{ID: "l1", Name: "哈哈哈", Color: "#ef4444"}, {ID: "l2", Name: "Later", Color: "#3b82f6", SortOrder: 1}}
		for _, k := range []string{"favorites", "inbox", "todo", "in_progress", "label:l1"} {
			a.sb.gtdOpen[k] = true
		}
		a.threads = nil
		for i, r := range rows {
			x := api.Thread{ID: "t" + itoa(i+1), Title: r.title, UpdatedAt: now, IsFavorited: r.fav, Metadata: meta(r.status, r.labels...)}
			if r.ws != "" {
				w := r.ws
				x.WorkspaceID = &w
			}
			a.threads = append(a.threads, x)
		}
		a.current = "t1"
		a.state("t1").data = &api.ThreadWithMessages{Thread: a.threads[0]}
		for _, dark := range []bool{false, true} {
			tt := ui.NewTester(a.View, 1000, 820)
			tt.SetScale(2)
			tt.SetDark(dark)
			for i := 0; i < 40; i++ {
				tt.Advance(16 * time.Millisecond)
				tt.Frame()
			}
			if !tt.HasText("35新加坡元汇率换算") {
				t.Fatalf("%s: no open row: %v", mode, tt.Texts())
			}
			if mode == "gtd" {
				for _, s := range []string{"Status", "Labels", "哈哈哈"} {
					if !tt.HasText(s) {
						t.Fatalf("gtd: no %q: %v", s, tt.Texts())
					}
				}
			}
			if dir := os.Getenv("ALMA_SBP_SHOTS"); dir != "" {
				name := "sbp-" + mode
				if dark {
					name += "-dark"
				}
				f, _ := os.Create(dir + "/" + name + ".png")
				png.Encode(f, tt.Image())
				f.Close()
			}
		}
	}
}
