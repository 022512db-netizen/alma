package lead

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// askFake is fake with threads that ask.
type askFake struct {
	*fake
	amu      sync.Mutex
	asks     map[string]*Ask // by ref
	next     map[string]*Ask // what a ref asks once answered
	answered []AskAnswer
	fail     error
	pr       *jsonx.Object
	prLooks  int
}

func (f *askFake) ChildAsk(_ context.Context, p *Ref) (*Ask, error) {
	f.amu.Lock()
	defer f.amu.Unlock()
	return f.asks[refString(p)], nil
}

func (f *askFake) AnswerChild(_ context.Context, p *Ref, _ *Ask, answers []AskAnswer) error {
	f.amu.Lock()
	defer f.amu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.answered = append(f.answered, answers...)
	r := refString(p)
	f.asks[r] = f.next[r]
	delete(f.next, r)
	return nil
}

func (f *askFake) ChildPR(context.Context, *Ref) *jsonx.Object {
	f.amu.Lock()
	defer f.amu.Unlock()
	f.prLooks++
	return f.pr
}

func (f *askFake) set(ref string, a *Ask) {
	f.amu.Lock()
	defer f.amu.Unlock()
	f.asks[ref] = a
}

func refString(p *Ref) string {
	switch {
	case p.Kind == "alma":
		return "alma:" + p.ThreadID
	case p.ComputerID != "":
		return "herdr:" + p.ComputerID + "/" + p.Pane
	}
	return "herdr:" + p.Pane
}

func pickOne(q string, labels ...string) *Ask {
	x := AskQuestion{Question: q}
	for i, l := range labels {
		x.Options = append(x.Options, AskOption{Label: l, Num: i + 1})
	}
	a := &Ask{Source: "screen", Questions: []AskQuestion{x}}
	a.ID = ScreenAskID(a)
	return a
}

// askRig is a lead with one coding agent that waits for a choice.
func askRig(t *testing.T) (*rig, *askFake, string, *Ask) {
	t.Helper()
	r := newRig(t)
	f := &askFake{fake: r.f, asks: map[string]*Ask{}, next: map[string]*Ask{}}
	r.svc.Stop()
	r.svc = r.open(Options{Host: f})
	t.Cleanup(r.svc.Stop)
	must(r.svc.StartLead(r.ctx, obj(t, `{"ref":"alma:lead1"}`)))
	c := must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","agent":"claude","title":"Fix","brief":"Fix the login."}`)))
	ref := str(at(c, "ref"))
	a := pickOne("Which database?", "SQLite", "Postgres")
	f.set(ref, a)
	r.f.setPane(0, "blocked")
	r.svc.Sweep(r.ctx)
	return r, f, ref, a
}

func links(r *rig, t *testing.T) *jsonx.Object {
	return must(r.svc.Links(r.ctx, obj(t, `{"ref":"alma:lead1"}`)))
}

func TestAskInTheThreadsRow(t *testing.T) {
	r, f, ref, a := askRig(t)
	expectAt(t, links(r, t), map[string]any{
		"children.0.state": "needs_you", "children.0.ask.id": a.ID, "children.0.ask.source": "screen",
		"children.0.ask.questions.0.question":        "Which database?",
		"children.0.ask.questions.0.options.1.label": "Postgres",
	})
	// The next question takes its place, in the same state.
	b := pickOne("Which port?", "80", "8080")
	f.set(ref, b)
	r.svc.Sweep(r.ctx)
	expectAt(t, links(r, t), map[string]any{"children.0.ask.id": b.ID})
	// It goes with the state.
	r.f.setPane(0, "working")
	r.svc.Sweep(r.ctx)
	l := links(r, t)
	expectAt(t, l, map[string]any{"children.0.state": "working"})
	if o := at(l, "children.0").(*jsonx.Object); o.Val("ask") != nil {
		t.Fatalf("a working thread asks: %s", js(o))
	}
}

func TestAnswer(t *testing.T) {
	r, f, ref, a := askRig(t)
	body := func(ask, answers string) *jsonx.Object {
		return obj(t, `{"lead":"alma:lead1","child":"#1","ask":"`+ask+`","answers":`+answers+`}`)
	}
	for _, c := range []struct {
		ask, answers string
		want         int
	}{
		{"screen-other", `[{"selected":[1]}]`, 409},
		{a.ID, `[]`, 400},
		{a.ID, `[{"selected":[]}]`, 400},
		{a.ID, `[{"selected":[3]}]`, 400},
		{a.ID, `[{"selected":[1.5]}]`, 400},
		{a.ID, `[{"selected":[1,2]}]`, 400},
		{a.ID, `[{"selected":[1],"text":"both"}]`, 400},
	} {
		if _, err := r.svc.Answer(r.ctx, body(c.ask, c.answers)); status(err) != c.want {
			t.Errorf("%s %s: %v, want %d", c.ask, c.answers, err, c.want)
		}
	}
	if len(f.answered) != 0 {
		t.Fatalf("answered %+v", f.answered)
	}

	// One question leads to the next: still the user's turn.
	b := pickOne("Which port?", "80", "8080")
	f.next[ref] = b
	got := must(r.svc.Answer(r.ctx, body(a.ID, `[{"selected":[2]}]`)))
	expectAt(t, got, map[string]any{"state": "needs_you", "ask.id": b.ID})
	if len(f.answered) != 1 || f.answered[0].Selected[0] != 2 {
		t.Fatalf("answered %+v", f.answered)
	}
	// The last one: herdr still says blocked, the choice is gone.
	got = must(r.svc.Answer(r.ctx, body(b.ID, `[{"selected":[1]}]`)))
	expectAt(t, got, map[string]any{"state": "working"})
	r.svc.Sweep(r.ctx)
	expectAt(t, links(r, t), map[string]any{"children.0.state": "working"})
	// Answered twice, by a card that was not redrawn yet.
	if _, err := r.svc.Answer(r.ctx, body(b.ID, `[{"selected":[1]}]`)); status(err) != 409 {
		t.Fatalf("a second answer: %v", err)
	}
	// A host's refusal is the client's.
	f.set(ref, a)
	f.fail = &Error{Status: 409, Msg: "gone"}
	if _, err := r.svc.Answer(r.ctx, body(a.ID, `[{"selected":[1]}]`)); status(err) != 409 {
		t.Fatalf("refused: %v", err)
	}
	f.fail = errors.New("no herdr")
	if _, err := r.svc.Answer(r.ctx, body(a.ID, `[{"selected":[1]}]`)); err == nil {
		t.Fatal("a failed answer went through")
	}
}

func TestAnswerWithoutAskers(t *testing.T) {
	r := newRig(t)
	must(r.svc.StartLead(r.ctx, obj(t, `{"ref":"alma:lead1"}`)))
	must(r.svc.Spawn(r.ctx, obj(t, `{"lead":"alma:lead1","agent":"codex","title":"Blocked","brief":"b"}`)))
	r.svc.Sweep(r.ctx)
	if _, err := r.svc.Answer(r.ctx, obj(t, `{"lead":"alma:lead1","child":"#1","ask":"x","answers":[]}`)); status(err) != 501 {
		t.Fatalf("answer: %v", err)
	}
	expectAt(t, must(r.svc.Detail(r.ctx, obj(t, `{"lead":"alma:lead1","child":"#1"}`))),
		map[string]any{"child.state": "needs_you", "says": "reply of w1:p99", "pr": nil})
}

func TestAnswersOf(t *testing.T) {
	a := &Ask{Source: "screen", Questions: []AskQuestion{{Multi: true, Custom: true, Options: []AskOption{{Label: "A"}, {Label: "B"}, {Label: "Other", Kind: "text"}}}}}
	read := func(s string) ([]AskAnswer, error) { return answersOf(a, obj(t, `{"a":`+s+`}`).Val("a")) }
	got, err := read(`[{"selected":[2,2,1],"text":" mine "}]`)
	if err != nil || len(got[0].Selected) != 2 || got[0].Text != "mine" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := read(`[{"selected":[3]}]`); status(err) != 400 {
		t.Fatalf("a text option without text: %v", err)
	}
	// Nothing ticked can be sent on a screen, not on a card.
	if _, err := read(`[{"selected":[]}]`); err != nil {
		t.Fatal(err)
	}
	a.Source = "question"
	if _, err := read(`[{"selected":[]}]`); status(err) != 400 {
		t.Fatalf("an empty card: %v", err)
	}
}

func TestDetail(t *testing.T) {
	r, f, _, a := askRig(t)
	f.pr = obj(t, `{"number":12,"state":"OPEN"}`)
	get := func() *jsonx.Object {
		return must(r.svc.Detail(r.ctx, obj(t, `{"lead":"alma:lead1","child":"#1"}`)))
	}
	expectAt(t, get(), map[string]any{"child.n": 1, "child.ask.id": a.ID})
	// The pull request is looked up beside it, and never waited for.
	for i := 0; ; i++ {
		if d := get(); d.Val("pr") != nil {
			expectAt(t, d, map[string]any{"pr.number": 12})
			break
		}
		if i > 200 {
			t.Fatal("no pull request")
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.amu.Lock()
	defer f.amu.Unlock()
	if f.prLooks != 1 {
		t.Fatalf("looked %d times", f.prLooks)
	}
}

func TestReportSaysWhatItAsks(t *testing.T) {
	a := pickOne("Which database?", "SQLite", "Postgres")
	a.Title, a.Questions[0].Options[0].Description = "Storage", "one file"
	r := reportText([]reportItem{{n: 1, title: "Fix", agent: "claude", state: "needs_you", asks: a.text()}}, 0)
	for _, w := range []string{"It asks the user:", "Storage", "Which database?", "1. SQLite — one file", "2. Postgres"} {
		if !strings.Contains(r, w) {
			t.Errorf("report lacks %q:\n%s", w, r)
		}
	}
	if (*Ask)(nil).text() != "" {
		t.Error("no ask says something")
	}
}

func TestScreenAskID(t *testing.T) {
	a, b := pickOne("Q?", "A", "B"), pickOne("Q?", "A", "B")
	b.Questions[0].Options[0].Checked = true
	if ScreenAskID(a) != ScreenAskID(b) {
		t.Error("a tick makes another ask")
	}
	b.Questions[0].Options[1].Kind = "text"
	c := ScreenAskID(b)
	b.Questions[0].Options[1].Label = "typed so far"
	if ScreenAskID(b) != c {
		t.Error("typing makes another ask")
	}
	if ScreenAskID(a) == ScreenAskID(pickOne("Q?", "A", "C")) || ScreenAskID(a) == ScreenAskID(pickOne("R?", "A", "B")) {
		t.Error("two asks share an id")
	}
}
