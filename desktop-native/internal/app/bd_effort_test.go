package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestBdReasoningEffortFieldAndEdits(t *testing.T) {
	a := &App{ctx: context.Background()}
	st := a.bdSt()
	st.boards = []bdBoard{{ID: "b1", Name: "Alma", Agent: "claude"}}
	st.boardID = "b1"
	st.launches = map[string]herdr.AgentLaunch{
		"claude": {
			Models:     []herdr.AgentModelOption{{ID: "opus", Label: "Opus"}},
			Efforts:    []string{"low", "medium", "high", "xhigh", "max"},
			ModelArgs:  []string{"--model", "{model}"},
			EffortArgs: []string{"--effort", "{effort}"},
		},
		"codex": {
			Models: []herdr.AgentModelOption{
				{ID: "gpt-5.4", Label: "GPT-5.4", HasEfforts: true, Efforts: []string{"low", "medium", "high", "xhigh"}},
				{ID: "gpt-5.3-codex-spark", Label: "Spark", HasEfforts: true, Efforts: []string{"low", "medium"}},
			},
			Efforts:    []string{"low", "medium", "high", "xhigh"},
			ModelArgs:  []string{"-m", "{model}"},
			EffortArgs: []string{"-c", "model_reasoning_effort={effort}"},
		},
		"opencode": {},
	}
	f := &bdForm{agent: "claude"}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().FillHeight().Background(p.Background).Padding(20).Gap(8).Children(func() {
			prevAgent := f.agent
			bdAgentChips(c, p, "a", &f.agent, []herdr.AgentKind{"claude", "codex", "pi", "agy"})
			if f.agent != prevAgent {
				a.bdClampEffort(st, f, true)
			}
			a.bdModelField(c, p, "m", f, true)
			a.bdEffortField(c, p, "e", f, true)
		})
	}, 460, 480)
	frames := func() {
		for range 12 {
			tt.Frame()
			tt.Advance(16 * time.Millisecond)
		}
	}
	frames()

	// Pick "Max" on claude.
	if err := tt.Click("Max"); err != nil {
		t.Fatal(err)
	}
	frames()
	if f.effort != "max" {
		t.Fatalf("expected effort max, got %q", f.effort)
	}

	// Switch to codex (does not support "max") -> clears effort.
	if err := tt.Click("Codex"); err != nil {
		t.Fatal(err)
	}
	frames()
	if f.agent != "codex" || f.effort != "" {
		t.Fatalf("expected codex with cleared effort, got agent=%q effort=%q", f.agent, f.effort)
	}

	// Pick "Extra high" on codex default/gpt-5.4, then switch model to Spark (low/medium only) -> clears effort.
	if err := tt.Click("Extra high"); err != nil {
		t.Fatal(err)
	}
	frames()
	if f.effort != "xhigh" {
		t.Fatalf("expected effort xhigh, got %q", f.effort)
	}
	pk := st.modelPick["m"]
	pk.open = true
	frames()
	if err := tt.Click("Spark"); err != nil {
		t.Fatal(err)
	}
	frames()
	if f.model != "gpt-5.3-codex-spark" || f.effort != "" {
		t.Fatalf("expected spark with cleared effort, got model=%q effort=%q", f.model, f.effort)
	}
	if _, ok := tt.Find("Extra high"); ok {
		t.Fatal("Spark should not show unsupported Extra high chip")
	}

	// Agent with zero supported efforts and empty f.effort hides the effort row.
	f.agent, f.model, f.effort = "opencode", "", ""
	frames()
	if _, ok := tt.Find("Thinking effort"); ok {
		t.Fatal("expected effort row hidden when agent supports no efforts")
	}

	// pi on a default model that takes no level says so instead of
	// hiding the row (Discord: Taichi94).
	st.launches["pi"] = herdr.AgentLaunch{
		Models:       []herdr.AgentModelOption{{ID: "acme/plain", Label: "plain", HasEfforts: true, Efforts: []string{}}},
		Efforts:      []string{"off", "low", "high"},
		ModelArgs:    []string{"--model", "{model}"},
		EffortArgs:   []string{"--thinking", "{effort}"},
		CurrentModel: "acme/plain",
	}
	f.agent, f.model, f.effort = "pi", "", ""
	frames()
	if _, ok := tt.Find("Thinking effort"); !ok {
		t.Fatal("pi's effort row is missing on a model that takes no level")
	}
	if _, ok := tt.Find("plain takes no thinking effort"); !ok {
		t.Fatalf("no reason shown: %q", tt.Texts())
	}

	// bdOpenCard populates detForm.effort and cardEdits diffs updates and clears cleanly.
	st.cards = []bdCard{{ID: "c1", BoardID: "b1", Title: "Fix", Agent: "claude", ReasoningEffort: "high"}}
	a.bdOpenCard("c1")
	if st.detForm.effort != "high" {
		t.Fatalf("detForm.effort = %q, want high", st.detForm.effort)
	}
	if m := st.cardEdits(&st.cards[0]); len(m) != 0 {
		t.Fatalf("expected no edits, got %v", m)
	}
	st.detForm.effort = "max"
	if m := st.cardEdits(&st.cards[0]); m["reasoningEffort"] != "max" {
		t.Fatalf("expected reasoningEffort=max in edits, got %v", m)
	}
	st.detForm.effort = ""
	if m := st.cardEdits(&st.cards[0]); m["reasoningEffort"] != "" {
		t.Fatalf("expected reasoningEffort=\"\" to clear in edits, got %v", m)
	}
}
