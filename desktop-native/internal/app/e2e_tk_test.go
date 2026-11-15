//go:build e2e

package app

// The Task tool and composer gaps (tk_*.go): the Task / TaskOutput cards
// with a live poll and a resume, the token chips, the ACP and plugin rows
// of the slash picker, the composer's remote folder picker and the file
// quote. $S/tkref/tk-ref.mjs shoots the Electron side.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func tkSeed() string {
	threads := []any{
		msgToolsThread("tk-task", "Run the audits.", []map[string]any{
			{"type": "tool-Task", "toolCallId": "tk-call-done", "state": "output-available",
				"input":  map[string]any{"description": "Audit the header styles", "agent_id": "explorer", "prompt": "look"},
				"output": map[string]any{"result": "The header uses **font-medium**; switch it to `font-semibold`.", "taskId": "tk-t1", "durationMs": 4200}},
			{"type": "tool-Task", "toolCallId": "tk-call-int", "state": "output-error", "errorText": "Interrupted (app restarted)",
				"input":  map[string]any{"description": "Refactor the sidebar", "agent_id": "coder", "prompt": "go"},
				"output": map[string]any{"taskId": "tk-t2"}},
			{"type": "tool-TaskOutput", "toolCallId": "tk-call-out", "state": "output-available",
				"input":  map[string]any{"task_id": "tk-gone-0123456789"},
				"output": map[string]any{"status": "running", "task_id": "tk-gone-0123456789", "updatedAt": "2026-10-30T11:00:10.000Z", "result": "Task is still running..."}},
			{"type": "text", "state": "done", "text": "Two audits ran; one was interrupted."},
		}),
		msgToolsThread("tk-cmp", "Hello there.", []map[string]any{
			{"type": "text", "state": "done", "text": "Hi! How can I help?"},
		}),
	}
	b, _ := json.Marshal(map[string]any{"threads": threads})
	return string(b)
}

// tkSeedSkill writes a personal skill and refreshes the skill list.
func tkSeedSkill(t *testing.T) {
	t.Helper()
	base := os.Getenv("ALMA_E2E_URL")
	resp, err := http.Get(base + "/api/skills-path")
	if err != nil {
		t.Fatal(err)
	}
	var sp struct{ PersonalPath string }
	json.NewDecoder(resp.Body).Decode(&sp)
	resp.Body.Close()
	if sp.PersonalPath == "" {
		t.Fatal("no skills path")
	}
	dir := filepath.Join(sp.PersonalPath, "tk-demo")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: tk-demo\ndescription: Demo skill for the token chips.\n---\n\nSay hi.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmpE2EPost(t, "POST", base+"/api/skills/refresh", map[string]any{})
}

// TestE2ETkTask shoots the three task cards collapsed and open: a
// completed run, an interrupted one with "Resume as New Run" and a
// TaskOutput whose running snapshot the live poll resolves as not found.
func TestE2ETkTask(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, tkSeed())
	defer a.Close()
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		a.msgUI = msgUIState{}
		a.tk.live = nil
		a.openThread("tk-task")
		p.until(t, "tk-task", 10*time.Second, tt, func() bool {
			ts := a.states["tk-task"]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
		})
		tt.Move(640, 20)
		tt.Advance(800 * time.Millisecond)
		shot(t, tt, scheme+"-tk-task-rest")
		if !tt.HasText("4s") { // ux32: the done run's own durationMs
			t.Errorf("%s: no elapsed on the done task: %v", scheme, tt.Texts())
		}

		// TaskOutput is an activity row: open the group, then the row, whose
		// detail is the TaskOutput card and starts the live poll.
		polled := func() bool { l := a.tk.live["tk-gone-0123456789"]; return l != nil && l.task != nil }
		for try := 0; try < 5 && a.tk.live["tk-gone-0123456789"] == nil; try++ {
			var hit string
			for _, s := range tt.Texts() {
				if strings.Contains(s, "Checked") || strings.Contains(s, "tk-gone") {
					hit = s
				}
			}
			if hit == "" {
				// the group is collapsed: expand it first
				for _, g := range []string{"1 tool used", "Expand activity"} {
					if tt.HasText(g) {
						hit = g
						break
					}
				}
			}
			if hit == "" {
				t.Fatalf("%s: no TaskOutput row: %v", scheme, tt.Texts())
			}
			tt.Click(hit)
			tt.Move(640, 20)
			tt.Advance(500 * time.Millisecond)
		}
		p.until(t, "live poll", 10*time.Second, tt, polled)
		if st := a.tk.live["tk-gone-0123456789"].task.Status; st != "not_found" {
			t.Errorf("%s: live status %q, want not_found", scheme, st)
		}

		s := a.msgTools()
		for _, k := range []string{"task:tk-call-done", "task:tk-call-int", "taskout:tk-call-out"} {
			s.taskSet[k], s.open[k] = true, true
		}
		tt.Frame()
		tt.Advance(800 * time.Millisecond)
		shot(t, tt, scheme+"-tk-task-open")
		if !tt.HasText("Resume as New Run") {
			t.Errorf("%s: no resume button: %v", scheme, tt.Texts())
		}
		if !tt.HasText("Task not found — it may have been cleaned up") {
			t.Errorf("%s: no not-found label", scheme)
		}

		// Resume: the sandbox has no such task, so it fails with a toast.
		if scheme == "light" {
			if err := tt.Click("Resume as New Run"); err != nil {
				t.Fatal(err)
			}
			p.until(t, "resume settles", 10*time.Second, tt, func() bool { return !a.tk.resuming["tk-t2"] })
			tt.Advance(400 * time.Millisecond)
			shot(t, tt, scheme+"-tk-task-resume-failed")
			a.toasts = nil // the dark shots start clean
		}
		for k := range s.open {
			delete(s.open, k)
		}
		for k := range s.taskSet {
			delete(s.taskSet, k)
		}
		tt.Advance(time.Second)
	}
}

// TestE2ETkComposer shoots the skill and reference chips, the slash
// picker with ACP and plugin commands and the remote folder picker.
func TestE2ETkComposer(t *testing.T) {
	tkSeedSkill(t)
	a, p, tt, _ := msgE2EStart(t, tkSeed())
	defer a.Close()
	const id = "tk-cmp"
	a.openThread(id)
	p.until(t, id, 10*time.Second, tt, func() bool {
		ts := a.states[id]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
	})
	a.cmpReloadLists()
	p.until(t, "skill", 10*time.Second, tt, func() bool { return a.cmpSkillNames()["tk-demo"] })
	pause := func(d time.Duration) {
		end := time.Now().Add(d)
		p.until(t, "pause", d+5*time.Second, tt, func() bool { return time.Now().After(end) })
		tt.Advance(d)
	}
	focus := func() {
		if r, ok := tt.Find("Type a message..."); ok {
			tt.ClickAt(r.X+20, r.Y+r.H/2)
		}
		tt.Move(640, 20)
	}
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		a.draft[id] = ""
		if a.cmp.refs != nil {
			delete(a.cmp.refs.toks, id)
		}
		a.cmpSetSkills(id, cmpSel{auto: true})
		tt.Advance(300 * time.Millisecond)
		focus()

		// A skill token through the slash picker, then a reference token
		// through the @ picker.
		tt.Type("/tk-demo")
		p.until(t, "slash", 5*time.Second, tt, func() bool {
			s := a.cmp.slash
			return s != nil && s.p.open && len(s.items) > 0
		})
		tt.Key(0, ui.KeyEnter)
		pause(300 * time.Millisecond)
		if got := a.draft[id]; got != "<tk-demo> " {
			t.Errorf("%s: skill pick draft %q", scheme, got)
		}
		tt.Type("and @skill:")
		p.until(t, "ref kind", 8*time.Second, tt, func() bool {
			s := a.cmp.refs
			return s != nil && s.p.open && !s.loading && s.dq == s.query && len(s.flat) > 0
		})
		pause(300 * time.Millisecond)
		tt.Key(0, ui.KeyEnter)
		pause(500 * time.Millisecond)
		tt.Type("please")
		pause(300 * time.Millisecond)
		if toks := a.cmp.refs.toks[id]; len(toks) != 1 {
			t.Errorf("%s: ref toks %+v draft %q", scheme, toks, a.draft[id])
		}
		if len(a.tk.chipBoxes) != 2 {
			t.Errorf("%s: chip boxes %d, want 2 (draft %q)", scheme, len(a.tk.chipBoxes), a.draft[id])
		}
		shot(t, tt, scheme+"-tk-chips")

		// The slash picker with an ACP agent's commands and a plugin's.
		ts := a.states[id]
		oldModel := ts.data.Model
		a.cmp.models = append(a.cmp.models, api.CmpModel{ProviderID: "tkacp", ID: "agent", Name: "Agent", ProviderType: "acp"})
		ts.data.Model = "tkacp:agent"
		if a.tk.acp == nil {
			a.tk.acp = map[string]*tkACPList{}
		}
		review := api.TkACPCommand{Name: "review", Description: "Review the current changes"}
		review.Input = &struct {
			Hint string `json:"hint"`
		}{Hint: "focus area"}
		a.tk.acp[id+"\x00tkacp"] = &tkACPList{cmds: []api.TkACPCommand{review, {Name: "init", Description: "Create an AGENTS.md for the project"}}}
		a.tk.plugins = []api.TkPluginCommand{{ID: "word-count.count", PluginID: "word-count", Title: "Count words", Description: "Count the words in the draft"}}
		a.tk.plugAt = time.Now().Add(time.Hour)
		a.tk.slashGen++
		a.draft[id] = ""
		pause(200 * time.Millisecond)
		focus()
		tt.Type("/")
		p.until(t, "slash acp", 5*time.Second, tt, func() bool {
			s := a.cmp.slash
			return s != nil && s.p.open && len(s.items) >= 4
		})
		pause(400 * time.Millisecond)
		shot(t, tt, scheme+"-tk-slash-acp")
		var kinds []int
		for _, it := range a.cmp.slash.items {
			kinds = append(kinds, it.kind)
		}
		if len(kinds) < 4 || kinds[0] != cmpSlashBuiltIn || kinds[1] != cmpSlashACP || kinds[3] != cmpSlashPlugin {
			t.Errorf("%s: slash order %v", scheme, kinds)
		}
		tt.Type("rev")
		pause(200 * time.Millisecond)
		tt.Key(0, ui.KeyEnter)
		pause(300 * time.Millisecond)
		if got := a.draft[id]; got != "/review " {
			t.Errorf("%s: ACP pick draft %q, want %q", scheme, got, "/review ")
		}
		a.cmp.models = a.cmp.models[:len(a.cmp.models)-1]
		ts.data.Model = oldModel
		a.tk.plugins = nil
		a.tk.slashGen++
		a.draft[id] = ""
		tt.Key(0, ui.KeyEscape)
		pause(300 * time.Millisecond)

		// The workspace selector's Remote Folder... opens the SSH browser.
		a.tkOpenRemotePicker(id)
		pause(700 * time.Millisecond)
		shot(t, tt, scheme+"-tk-remote")
		if !a.tk.ws.picker.dlg.open {
			t.Errorf("%s: remote picker did not open", scheme)
		}
		tt.Key(0, ui.KeyEscape)
		pause(500 * time.Millisecond)
	}
}

// TestE2ETkQuote selects lines in the file preview, shoots the Quote
// popup, quotes them and shoots the composer's quote card; the submit
// text is formatQuoteForSubmission's.
func TestE2ETkQuote(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(artScheme(dark), func(t *testing.T) {
			e := artE2ESetup(t, dark)
			a, tt := e.a, e.tt
			name := func(n string) string { return artScheme(dark) + "-tk-" + n }
			s := a.artS()
			e.wait(t, "workspace bound", func() bool { return a.artReady() })
			x, y := artRailButtonAt(0)
			tt.ClickAt(x, y)
			tt.Move(300, 500)
			e.idle(800 * time.Millisecond)
			e.wait(t, "tree", func() bool { return s.files.loaded && len(s.files.tree) > 0 })
			click := func(i int) {
				x, y := artTreeRowAt(i)
				tt.ClickAt(x, y)
				tt.Move(300, 500)
				e.idle(300 * time.Millisecond)
			}
			click(1)
			click(2)
			e.wait(t, "main.ts", func() bool { v := &s.files.view; return v.path == "src/main.ts" && !v.loading })
			e.idle(800 * time.Millisecond)

			from, ok := tt.Find("export function main(name: string): number {")
			to, ok2 := tt.Find("    console.log(msg, bye(name));")
			if !ok || !ok2 {
				t.Fatalf("code lines not found: %v", tt.Texts())
			}
			tt.Press(from.X+1, from.Y+from.H/2)
			for i := 1; i <= 6; i++ {
				f := float32(i) / 6
				tt.Move(from.X+1+(min(to.X+to.W, 1270)-from.X-1)*f, from.Y+from.H/2+(to.Y-from.Y)*f)
				e.idle(16 * time.Millisecond)
			}
			tt.Release(min(to.X+to.W-1, 1270), to.Y+to.H/2)
			e.idle(400 * time.Millisecond)
			if !a.tk.qPop.open {
				t.Fatal("no quote popup")
			}
			if a.tk.qPop.start != 4 || a.tk.qPop.end != 6 {
				t.Errorf("popup lines %d-%d, want 4-6", a.tk.qPop.start, a.tk.qPop.end)
			}
			shot(t, tt, name("quote-popup"))

			if err := tt.Click("Quote selection"); err != nil {
				t.Fatal(err)
			}
			e.idle(600 * time.Millisecond)
			q := a.tk.quote
			if q == nil || q.filePath != "src/main.ts" || q.start != 4 || q.end != 6 {
				t.Fatalf("quote %+v", q)
			}
			shot(t, tt, name("quote-card"))
			want := "<quote><file_path>src/main.ts</file_path><start_line>4</start_line><end_line>6</end_line><content>" +
				q.content + "</content></quote>What does this do?"
			if got := tkFormatQuote(q, "What does this do?"); got != want {
				t.Errorf("formatQuote %q", got)
			}
			if !strings.Contains(q.content, "export function main") || !strings.Contains(q.content, "console.log") {
				t.Errorf("quote content %q", q.content)
			}
		})
	}
}
