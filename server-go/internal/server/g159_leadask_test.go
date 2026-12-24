package server

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/lead"
	"github.com/yetone/alma/server-go/internal/toolapproval"
	"github.com/yetone/alma/server-go/internal/userquestion"
)

func leadAskObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsonx.Object)
}

func waitAsk(t *testing.T, h *leadHost, p *lead.Ref) *lead.Ask {
	t.Helper()
	for i := 0; i < 400; i++ {
		a, err := h.ChildAsk(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		if a != nil {
			return a
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no ask")
	return nil
}

func TestG159LeadAskApproval(t *testing.T) {
	t.Setenv("ALMA_TOOL_APPROVAL", "ask")
	s := newG159Server(t)
	s.Approvals = &toolapproval.Dispatcher{Phones: func() bool { return true }}
	h := &leadHost{s: s}
	ctx := context.Background()
	p := lead.ParseRef("alma:t1")
	if a, err := h.ChildAsk(ctx, p); a != nil || err != nil {
		t.Fatal(a, err)
	}
	got := make(chan toolapproval.Decision, 1)
	go func() {
		got <- s.Approvals.Request(ctx, toolapproval.InputFrom(leadAskObj(t, `{"source":"bash","title":"Run a command","message":"why\n\ngit push","threadId":"t1",
			"metadata":{"command":"git push","basis":"model","description":"Pushes the branch","riskLevel":"high"}}`)))
	}()
	a := waitAsk(t, h, p)
	if a.Source != "approval" || a.Title != "Run a command" || a.Code != "git push" || a.Detail != "Pushes the branch" || !a.Danger ||
		len(a.Questions) != 1 || len(a.Questions[0].Options) != 3 || a.Questions[0].Options[2].Kind != "deny" {
		t.Fatalf("%+v", a)
	}
	// Another thread's card is not this one's.
	if x, _ := h.ChildAsk(ctx, lead.ParseRef("alma:t2")); x != nil {
		t.Fatalf("%+v", x)
	}
	pick := []lead.AskAnswer{{Selected: []int{1}}}
	if err := h.AnswerChild(ctx, p, a, pick); err != nil {
		t.Fatal(err)
	}
	if d := <-got; !d.Approved || d.Action != "allow_once" {
		t.Fatalf("%+v", d)
	}
	if err := h.AnswerChild(ctx, p, a, pick); leadErrStatus(err) != 409 {
		t.Fatal(err)
	}
}

func TestG159LeadAskQuestion(t *testing.T) {
	s := newG159Server(t)
	s.Questions = &userquestion.Dispatcher{}
	defer s.Questions.Subscribe(func([]byte) {})()
	h := &leadHost{s: s}
	ctx := context.Background()
	p := lead.ParseRef("alma:t1")
	got := make(chan userquestion.Result, 1)
	go func() {
		got <- s.Questions.Request(ctx, userquestion.InputFrom(leadAskObj(t, `{"threadId":"t1","questions":[
			{"header":"DB","question":"Which database?","options":[{"label":"SQLite","description":"one file"},{"label":"Postgres"}],"allowCustomAnswer":true},
			{"header":"Extras","question":"Which extras?","multiSelect":true,"options":[{"label":"Cache"},{"label":"Queue"}]}]}`)))
	}()
	a := waitAsk(t, h, p)
	if a.Source != "question" || len(a.Questions) != 2 || !a.Questions[0].Custom || !a.Questions[1].Multi || a.Questions[0].Options[0].Description != "one file" {
		t.Fatalf("%+v", a)
	}
	if err := h.AnswerChild(ctx, p, a, []lead.AskAnswer{{Text: "DuckDB"}, {Selected: []int{2, 1}}}); err != nil {
		t.Fatal(err)
	}
	if r := <-got; r.Action != "accept" || jsonx.MarshalString(r.Answers) != `[{"selected":[],"custom":"DuckDB"},{"selected":["Queue","Cache"]}]` {
		t.Fatalf("%s %s", r.Action, jsonx.MarshalString(r.Answers))
	}
}

func TestG159LeadAskScreen(t *testing.T) {
	steps := func(a *lead.Ask, an lead.AskAnswer) string {
		out := []any{}
		for _, o := range screenSteps(&a.Questions[0], an) {
			out = append(out, o)
		}
		return jsonx.MarshalString(out)
	}
	one := askOfScreen(&herdr.ScreenChoice{Question: "Proceed?", Code: "rm -rf build", Options: []herdr.ScreenOption{
		{Num: 1, Label: "Yes"}, {Num: 2, Label: "No, and say why", Text: true}}})
	if q := one.Questions[0]; q.Multi || !q.Custom || q.Options[1].Kind != "text" || one.Code != "rm -rf build" || one.ID == "" {
		t.Fatalf("%+v", one)
	}
	many := askOfScreen(&herdr.ScreenChoice{Question: "Which?", Multi: true, Options: []herdr.ScreenOption{
		{Num: 1, Label: "Search", Box: true}, {Num: 2, Label: "Sync", Box: true, Checked: true},
		{Num: 3, Label: "Type something", Box: true, Text: true}, {Num: 4, Label: "Chat about this"}}})
	if len(many.Questions[0].Options) != 3 {
		t.Fatalf("%+v", many)
	}
	for _, c := range []struct {
		a    *lead.Ask
		an   lead.AskAnswer
		want string
	}{
		{one, lead.AskAnswer{Selected: []int{1}}, `[{"option":1}]`},
		{one, lead.AskAnswer{Selected: []int{2}, Text: "use make"}, `[{"option":2,"text":"use make"}]`},
		{one, lead.AskAnswer{Text: "use make"}, `[{"option":2,"text":"use make"}]`},
		{many, lead.AskAnswer{Selected: []int{2}}, `[{"submit":true}]`},
		{many, lead.AskAnswer{Selected: []int{1}}, `[{"option":1},{"option":2},{"submit":true}]`},
		{many, lead.AskAnswer{Selected: []int{2, 3}, Text: "Export"}, `[{"option":3,"text":"Export"},{"submit":true}]`},
	} {
		if got := steps(c.a, c.an); got != c.want {
			t.Errorf("steps %s, want %s", got, c.want)
		}
	}
}
