package turns

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/userquestion"
)

func TestAskUserRun(t *testing.T) {
	in, ok := nativeValidate("AskUserQuestion", mustJS(t, `{"questions":[
		{"question":"Lang?","header":"L","options":[{"label":"Go","description":""},{"label":"TS","description":"typed"}]},
		{"question":"Tags?","header":"T","multiSelect":true,"options":[{"label":"a"},{"label":"b"}]},
		{"question":"Why?","header":"W","options":[]},
		{"question":"Lang?","header":"dup","options":[]}]}`))
	if !ok {
		t.Fatal("validate")
	}
	qs, multi, items, ok := askUserItems(in)
	if !ok || len(items) != 4 {
		t.Fatal("items")
	}
	if got := jsonx.MarshalString(items[0]); got != `{"header":"L","question":"Lang?","multiSelect":false,"allowCustomAnswer":true,"options":[{"label":"Go"},{"label":"TS","description":"typed"}]}` {
		t.Fatalf("item %s", got)
	}
	src := "chat"
	cfg := &nodebridge.TurnNativeAskUser{Source: &src}
	d := &userquestion.Dispatcher{}
	shown := make(chan string, 4)
	d.Subscribe(func(b []byte) {
		v, _ := jsonx.Parse(b)
		o, _ := jsonx.AsObject(v)
		if o.Val("type") == "show" {
			r, _ := jsonx.AsObject(o.Val("request"))
			if md := jsonx.MarshalString(r.Val("metadata")); md != `{"source":"chat","isSubagent":false,"toolCallId":"call1"}` || r.Val("threadId") != "th" || r.Val("source") != "claude" {
				t.Errorf("request %s", jsonx.MarshalString(r))
			}
			shown <- r.Val("requestId").(string)
		}
	})
	ask := func(resp string) string {
		t.Helper()
		ch := make(chan any, 1)
		go func() {
			out, _ := askUserRun(context.Background(), d, cfg, "th", "call1", qs, multi, items)
			ch <- out
		}()
		id := <-shown
		v, _ := jsonx.Parse([]byte(resp))
		d.Respond(id, v)
		return jsjson.MarshalString(<-ch)
	}
	if got, want := ask(`{"action":"accept","answers":[{"selected":["Go","TS"]},{"selected":["a","b"]},{"selected":[],"custom":"  because  "},{"selected":["x"]}]}`),
		`{"answers":{"Lang?":"x","Tags?":"a, b","Why?":"because"},"skipped":false,"message":"The user answered."}`; got != want {
		t.Errorf("accept:\n got %s\nwant %s", got, want)
	}
	if got, want := ask(`{"action":"accept","answers":[{"selected":[],"custom":"  "}]}`), `{"answers":{},"skipped":true,"message":"The user left the question(s) blank."}`; got != want {
		t.Errorf("blank: %s", got)
	}
	if got := ask(`{"action":"decline"}`); !strings.Contains(got, `"message":"The user skipped the question(s) without choosing an answer."`) {
		t.Errorf("decline: %s", got)
	}
	if got := ask(`{"action":"cancel"}`); got != `{"answers":{},"skipped":true,"message":"The user dismissed the question without answering."}` {
		t.Errorf("cancel: %s", got)
	}
	// No client: declined at once with Node's no-window text.
	out, _ := askUserRun(context.Background(), &userquestion.Dispatcher{}, &nodebridge.TurnNativeAskUser{}, "th", "", qs, multi, items)
	if got := jsjson.MarshalString(out); got != `{"answers":{},"skipped":true,"message":"No interactive window was available to ask the user; proceed using your best judgment."}` {
		t.Errorf("no window: %s", got)
	}
	// A "__proto__" question stays in Node.
	p, _ := nativeValidate("AskUserQuestion", mustJS(t, `{"questions":[{"question":"__proto__","header":"x","options":[]}]}`))
	if _, _, _, ok := askUserItems(p); ok {
		t.Error("__proto__ handled")
	}
}

func mustJS(t *testing.T, s string) any {
	t.Helper()
	v, err := jsjson.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
