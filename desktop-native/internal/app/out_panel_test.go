package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The Outputs panel is one heading; subagents' outputs are a picker beside
// it, there only when there is a choice, never a second row of tabs.
func TestOutPanelPicker(t *testing.T) {
	at := time.Date(2026, 11, 30, 1, 51, 0, 0, time.Local)
	mainFiles := []outFile{{path: "docs/launch-notes.md", rel: "docs/launch-notes.md", at: at, content: "# Launch notes"}}
	subFiles := []outFile{{path: "docs/metrics.csv", rel: "docs/metrics.csv", at: at, content: "week,actives"}}
	task := func(id, title string, running bool, files []outFile, result string) outTask {
		return outTask{id: id, title: title, running: running, at: at,
			output: func(*outSubMemo) outTaskOut { return outTaskOut{files: files, result: result} }}
	}
	cases := []struct {
		name   string
		files  []outFile
		tasks  []outTask
		picker bool
	}{
		{"no outputs", nil, nil, false},
		{"the chat's own only", mainFiles, nil, false},
		{"one subagent", mainFiles, []outTask{task("g1", "Survey competitor pricing", false, nil, "Three tiers.")}, true},
		{"several subagents", mainFiles, []outTask{
			task("g2", "Collect launch metrics", true, subFiles, ""),
			task("g1", "Survey competitor pricing", false, nil, "Three tiers."),
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := outPickerShown(tc.tasks); got != tc.picker {
				t.Fatalf("outPickerShown = %v, want %v", got, tc.picker)
			}
			a := New()
			t.Cleanup(a.Close)
			p := theme.Light()
			st := &outPanelSt{}
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Width(300).Height(640).Children(func() {
					a.outPanel(c, p, st, tc.files, tc.tasks, outOps{})
				})
			}, 300, 640)
			frames := func() {
				for range 20 {
					tt.Advance(16 * time.Millisecond)
					tt.Frame()
				}
			}
			frames()
			texts := strings.Join(tt.Texts(), " | ")
			if n := len(tt.FindAll("Outputs")); n != 1 {
				t.Errorf("want the one heading Outputs, found %d: %s", n, texts)
			}
			for _, bad := range []string{"Subtasks", "Outputs 1", "Subagent 2", "Subtasks 2"} {
				if strings.Contains(texts, bad) {
					t.Errorf("a nested tab %q: %s", bad, texts)
				}
			}
			if got := tt.HasText("Main"); got != tc.picker {
				t.Fatalf("picker shown = %v, want %v: %s", got, tc.picker, texts)
			}
			if len(tc.files) > 0 && !tt.HasText("launch-notes.md") {
				t.Errorf("the chat's own files are not shown first: %s", texts)
			}
			if !tc.picker {
				return
			}
			// The picker's menu: the chat's own, then each subagent.
			if err := tt.Click("Main"); err != nil {
				t.Fatal(err)
			}
			frames()
			for _, s := range []string{"Subagents", "Survey competitor pricing"} {
				if !tt.HasText(s) {
					t.Fatalf("no %q in the picker's menu: %s", s, strings.Join(tt.Texts(), " | "))
				}
			}
			want := tc.tasks[0]
			if err := tt.Click(want.title); err != nil {
				t.Fatal(err)
			}
			frames()
			if st.task != want.id || st.pick {
				t.Fatalf("picked %q (menu open %v), want %q", st.task, st.pick, want.id)
			}
			texts = strings.Join(tt.Texts(), " | ")
			if tt.HasText("launch-notes.md") || tt.HasText("Main") {
				t.Errorf("the chat's own outputs still shown: %s", texts)
			}
			switch {
			case len(want.output(nil).files) > 0:
				if !tt.HasText("metrics.csv") {
					t.Errorf("the subagent's file is not shown: %s", texts)
				}
			default:
				if !tt.HasText("Three tiers.") {
					t.Errorf("the subagent's answer is not shown: %s", texts)
				}
			}
			if n := len(tt.FindAll("Outputs")); n != 1 {
				t.Errorf("still the one heading, found %d: %s", n, texts)
			}
			// Back to the chat's own.
			if err := tt.Click(want.title); err != nil {
				t.Fatal(err)
			}
			frames()
			if err := tt.Click("Main"); err != nil {
				t.Fatal(err)
			}
			frames()
			if st.task != "" || !tt.HasText("launch-notes.md") {
				t.Errorf("not back to the chat's own: task %q: %s", st.task, strings.Join(tt.Texts(), " | "))
			}
			// A picked subagent that is gone shows the chat's own again.
			st.task = "gone"
			frames()
			if !tt.HasText("launch-notes.md") {
				t.Errorf("a vanished pick left the panel empty: %s", strings.Join(tt.Texts(), " | "))
			}
		})
	}
}
