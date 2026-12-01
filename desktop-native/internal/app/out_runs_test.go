package app

import (
	"encoding/json"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func outRunsMsg(id, role, text, personal string) api.Message {
	m := api.Message{ID: id, CreatedAt: "2026-12-01T10:00:00Z"}
	m.Message.Role = role
	m.Message.Parts = []api.Part{{Type: "text", Text: text}}
	if personal != "" {
		m.Metadata.Extra = map[string]json.RawMessage{"personal": json.RawMessage(personal)}
	}
	return m
}

// The runs the main conversation dispatched are read from its notices:
// one per run, in the order first told of, a later notice bringing its
// title, status and report up to date; a run with no thread of its own
// (a herdr pane's) and a notice that is no run's are left out.
func TestOutRunsFromNotices(t *testing.T) {
	msgs := []api.Message{
		outRunsMsg("u1", "user", "make a deck and a budget sheet", ""),
		outRunsMsg("n1", "assistant", "Working on the deck.", `{"type":"message","status":"progress","runId":"r1","kind":"dispatch","threadId":"t1"}`),
		outRunsMsg("n2", "assistant", "Working on the budget.", `{"type":"message","status":"progress","runId":"r2","kind":"dispatch","threadId":"t2"}`),
		outRunsMsg("n3", "assistant", "Pane says hi.", `{"type":"message","status":"progress","title":"herdr · alma","herdrPaneId":"w1:p2"}`),
		outRunsMsg("n4", "assistant", "Deck is at ~/deck.pptx.", `{"type":"message","runId":"r1","kind":"dispatch","status":"done","title":"Launch deck","threadId":"t1"}`),
		outRunsMsg("n5", "assistant", "Budget failed: no data.", `{"type":"message","runId":"r2","kind":"dispatch","status":"failed","title":"Budget sheet","threadId":"t2"}`),
		outRunsMsg("n6", "assistant", "Checked in.", `{"type":"routine","jobId":"j"}`),
		outRunsMsg("n7", "user", "spoofed", `{"type":"message","runId":"r9","threadId":"t9"}`),
	}
	got := outRuns(msgs)
	if len(got) != 2 {
		t.Fatalf("runs = %+v, want r1 and r2", got)
	}
	want := []struct{ run, thread, title, status, report string }{
		{"r1", "t1", "Launch deck", "done", "Deck is at ~/deck.pptx."},
		{"r2", "t2", "Budget sheet", "failed", "Budget failed: no data."},
	}
	for i, w := range want {
		g := got[i]
		if g.runID != w.run || g.threadID != w.thread || g.title != w.title || g.status != w.status || g.report != w.report {
			t.Errorf("run %d = %+v, want %+v", i, g, w)
		}
	}
	if !outRunActive("progress") || !outRunActive("waiting") || outRunActive("done") || outRunActive("failed") {
		t.Error("outRunActive: progress/waiting go on, done/failed do not")
	}
}

// A run's outputs come from its own thread: the files that thread wrote,
// with its report standing in until the thread is read.
func TestArtRunOutputsReadsTheRunsThread(t *testing.T) {
	a := &App{states: map[string]*threadState{}}
	r := outRunRef{runID: "r1", threadID: "t1", status: "done", report: "Deck is at /work/deck.md."}
	defer delete(outRunThreads, "t1")

	// Not read yet, and no client to read it with: the report stands in.
	if out := a.artRunOutputs(r, "/work", &outSubMemo{}); len(out.files) != 0 || out.result != r.report {
		t.Fatalf("before the read = %+v, want the report", out)
	}

	w := outRunsMsg("m1", "assistant", "", "")
	w.Message.Parts = []api.Part{{Type: "tool-Write", ToolCallID: "c1", State: "output-available",
		Input: json.RawMessage(`{"file_path":"/work/deck.md","content":"# Launch"}`)}}
	outRunThreads["t1"].msgs, outRunThreads["t1"].ok = []api.Message{w}, true
	out := a.artRunOutputs(r, "/work", &outSubMemo{})
	if len(out.files) != 1 || out.files[0].path != "/work/deck.md" {
		t.Fatalf("files = %+v, want /work/deck.md", out.files)
	}
}

// The picker lists the conversation's subagents and the runs it
// dispatched under headings of their own; picking a run shows its files.
func TestOutPanelPickerDispatchedRuns(t *testing.T) {
	at := time.Now()
	runFiles := []outFile{{path: "/work/deck.md", rel: "deck.md", at: at, content: "# Launch"}}
	tasks := []outTask{
		{id: "g1", title: "Survey competitor pricing", at: at,
			output: func(*outSubMemo) outTaskOut { return outTaskOut{result: "Three tiers."} }},
		{id: "run:r1", title: "Launch deck", run: true, at: at,
			output: func(*outSubMemo) outTaskOut { return outTaskOut{files: runFiles} }},
		{id: "run:r2", title: "Budget sheet", run: true, running: true, at: at,
			output: func(*outSubMemo) outTaskOut { return outTaskOut{loading: true} }},
	}
	a := New()
	t.Cleanup(a.Close)
	st := &outPanelSt{}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(300).Height(640).Children(func() {
			a.outPanel(c, theme.Light(), st, []outFile{{path: "/work/notes.md", rel: "notes.md", at: at}}, tasks, outOps{})
		})
	}, 300, 640)
	frames := func() {
		for range 20 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	if err := tt.Click("Main"); err != nil {
		t.Fatal(err)
	}
	frames()
	texts := strings.Join(tt.Texts(), " | ")
	for _, want := range []string{"Subagents", "Survey competitor pricing", "Dispatched runs", "Launch deck", "Budget sheet"} {
		if !tt.HasText(want) {
			t.Errorf("menu lacks %q: %s", want, texts)
		}
	}
	sub, _ := tt.Find("Survey competitor pricing")
	if run, _ := tt.Find("Launch deck"); run.Y <= sub.Y {
		t.Errorf("dispatched runs are not under the subagents: %s", texts)
	}
	if out := os.Getenv("OUT_RUNS_SHOT"); out != "" {
		if f, err := os.Create(out + "-menu.png"); err == nil {
			png.Encode(f, tt.Image())
			f.Close()
		}
	}
	if err := tt.Click("Launch deck"); err != nil {
		t.Fatal(err)
	}
	frames()
	if !tt.HasText("deck.md") || tt.HasText("notes.md") {
		t.Errorf("picking a run does not show its own files: %s", strings.Join(tt.Texts(), " | "))
	}
	if out := os.Getenv("OUT_RUNS_SHOT"); out != "" {
		if f, err := os.Create(out + "-run.png"); err == nil {
			png.Encode(f, tt.Image())
			f.Close()
		}
	}
}
