package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// saber_er_48191 (Windows): with the Artifact panel dragged wide, the title
// row's parts lay over each other: the room for the window buttons was kept
// though the panel had them, the message count and the project's name never
// gave way. At every width of the panel nothing in the row may touch the
// next thing, and a row with room still says it all.
func TestTitleRowBesideWidePanel(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("zh")
	defer i18n.SetLanguage(prev)
	defer func(g string) { gwmGOOS = g }(gwmGOOS)

	const project, title = "sonic_build_image", "构建镜像失败的原因"
	scene := func(win int) (*App, *ui.Tester) {
		a, ts := liveApp()
		ws := "w1"
		a.threads[0].Title, a.threads[0].WorkspaceID = title, &ws
		ts.data.Thread = a.threads[0]
		a.sb.workspaces = []api.Workspace{{ID: ws, Name: project, Path: "/home/u/" + project}}
		a.sb.wsAsked = true
		a.cv.ws = map[string]*cvWorkspace{ws: {loaded: true, w: &api.CVWorkspace{ID: ws, Name: project, Path: "/home/u/" + project}}}
		for i := 0; i < 31; i++ {
			ts.data.Messages = append(ts.data.Messages, mustMsg(fmt.Sprint("m", i), []string{"user", "assistant"}[i%2], "第几条", i))
		}
		// Files the replies wrote: the Outputs & Sources button and its badge.
		for i := 1; i < 10; i++ {
			m := &ts.data.Messages[2*i-1]
			m.Message.Parts = append([]api.Part{w5cPart(t, fmt.Sprint("c", i), "Write", fmt.Sprintf(`{"file_path":"/home/u/%s/doc%d.md","content":"x"}`, project, i), `"ok"`)}, m.Message.Parts...)
		}
		a.sidebarShown = win > 700
		tt := ui.NewTester(a.View, win, 800)
		return a, tt
	}
	settle := func(tt *ui.Tester) {
		for i := 0; i < 8; i++ {
			tt.Advance(300e6)
			tt.Frame()
		}
	}
	// row is the title row's named parts that show, left to right.
	type part struct {
		name string
		r    ui.Rect
	}
	row := func(a *App, tt *ui.Tester, mainR float32) []part {
		var ps []part
		add := func(name, text string) {
			for _, r := range tt.FindAll(text) {
				if r.Y < 44 && r.W > 0 && r.X < mainR {
					ps = append(ps, part{name, r})
					return
				}
			}
		}
		add("project", project)
		add("title", title)
		add("count", "31 条消息")
		for i, r := range tbStripRects {
			ps = append(ps, part{fmt.Sprint("tool", i), r})
		}
		add("sources", mzT("outputsSources", "Outputs & Sources"))
		for i := range ps { // by x
			for j := i; j > 0 && ps[j].r.X < ps[j-1].r.X; j-- {
				ps[j], ps[j-1] = ps[j-1], ps[j]
			}
		}
		return ps
	}
	for _, goos := range []string{"windows", "darwin"} {
		gwmGOOS = goos
		for _, win := range []int{420, 520, 1100, 1366, 1600} {
			for _, panel := range []float32{0, 360, 520, 640, 760, 900} {
				name := fmt.Sprintf("%s-%d-panel%v", goos, win, panel)
				if win < 700 && panel > 0 {
					continue
				}
				a, tt := scene(win)
				settle(tt)
				if panel > 0 {
					a.apOpenArtifact(apArtifact{id: "art-1", typ: "code", title: "Mermaid Diagram", lang: "mermaid", content: "graph TD;A-->B"})
					a.apS().width = panel
				}
				settle(tt)
				mainR := float32(win) - a.pc.rightNow
				ps := row(a, tt, mainR)
				// How wide the conversation is: dragged over it, the panel
				// leaves a sliver, or nothing.
				mainW := mainR
				if a.sidebarShown {
					mainW -= a.sbLaidW()
				}
				if mainW <= 0 {
					continue
				}
				hasTitle := mainW < 300 // the traffic lights and the buttons take that
				for i, q := range ps {
					hasTitle = hasTitle || q.name == "title"
					if q.r.X+q.r.W > mainR+0.5 {
						t.Errorf("%s: %s %+v runs past the conversation's edge %.0f", name, q.name, q.r, mainR)
					}
					if i > 0 && ps[i-1].r.X+ps[i-1].r.W > q.r.X+0.5 {
						t.Errorf("%s: %s %+v lies over %s %+v", name, ps[i-1].name, ps[i-1].r, q.name, q.r)
					}
				}
				if !hasTitle {
					t.Errorf("%s: no title in the row: %+v", name, ps)
				}
				if mainW > 300 && !slices.ContainsFunc(ps, func(q part) bool { return q.name == "sources" }) {
					t.Errorf("%s: no Outputs & Sources button: %+v", name, ps)
				}
				if panel == 0 && win >= 1366 && !tt.HasText("31 条消息") {
					t.Errorf("%s: a row with room lost the message count", name)
				}
				if t.Failed() {
					t.Fatalf("%s: main %.0f wide, ends at %.0f: %+v", name, mainW, mainR, ps)
				}
				if win == 1366 || win == 420 {
					rfSave(t, tt, "title-row-"+name)
				}
			}
		}
	}

	// A meta with nothing left to show must not ask for frames forever.
	gwmGOOS = "windows"
	a, tt := scene(1100)
	a.apOpenArtifact(apArtifact{id: "art-1", typ: "code", title: "Mermaid Diagram", lang: "mermaid", content: "graph TD;A-->B"})
	a.apS().width = 640
	settle(tt)
	if m := a.cv.stripMeta; m.frames > 0 {
		before := m.frames
		for i := 0; i < 20; i++ {
			tt.Advance(16e6)
		}
		t.Logf("meta built %d more times over 20 ticks", a.cv.stripMeta.frames-before)
	}
}
