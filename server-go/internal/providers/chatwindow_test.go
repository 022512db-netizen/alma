package providers

import (
	"context"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestChatWindow(t *testing.T) {
	meta, _ := jsonx.AsObject(parseJSON(t, `{"contextWindows":{"p:m":200000,"p:a:b":0,"p:neg":-1,"p:half":1.5,"p:str":"8000","p:big":200000000}}`))
	for _, c := range []struct {
		model string
		want  int
		ok    bool
	}{{"m", 200000, true}, {"a:b", 0, true}, {"neg", 0, false}, {"half", 0, false}, {"str", 0, false}, {"big", 0, false}, {"none", 0, false}} {
		if n, ok := ChatWindow(meta, "p", c.model); n != c.want || ok != c.ok {
			t.Errorf("%s: %d %v", c.model, n, ok)
		}
	}
	for _, m := range []string{`{}`, `{"contextWindows":null}`, `{"contextWindows":[1]}`} {
		o, _ := jsonx.AsObject(parseJSON(t, m))
		if _, ok := ChatWindow(o, "p", "m"); ok {
			t.Errorf("%s has a window", m)
		}
	}
	if _, ok := ChatWindow(nil, "p", "m"); ok {
		t.Error("nil has a window")
	}
}

func TestWithChatWindow(t *testing.T) {
	const before = `{"id":"p","availableModels":[{"id":"x"},{"id":"m","name":"M","capabilityOverrides":{"vision":true,"contextWindow":1000000}}]}`
	row, _ := jsonx.AsObject(parseJSON(t, before))
	for _, c := range []struct {
		model  string
		window int
		want   string
	}{
		{"m", 200000, `{"id":"p","availableModels":[{"id":"x"},{"id":"m","name":"M","capabilityOverrides":{"vision":true,"contextWindow":200000}}]}`},
		{"m", 0, `{"id":"p","availableModels":[{"id":"x"},{"id":"m","name":"M","capabilityOverrides":{"vision":true}}]}`},
		{"new", 9000, `{"id":"p","availableModels":[{"id":"x"},{"id":"m","name":"M","capabilityOverrides":{"vision":true,"contextWindow":1000000}},{"id":"new","capabilityOverrides":{"contextWindow":9000}}]}`},
	} {
		if got := jsonx.MarshalString(WithChatWindow(row, c.model, c.window)); got != c.want {
			t.Errorf("%s %d: %s", c.model, c.window, got)
		}
	}
	if got := jsonx.MarshalString(row); got != before {
		t.Errorf("the row given changed: %s", got)
	}
}

func TestForChat(t *testing.T) {
	db := routetest.DB(t, `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT);
INSERT INTO chat_threads VALUES
 ('own', '{"contextWindows":{"p:m":200000}}'), ('auto', '{"contextWindows":{"p:m":0}}'),
 ('none', '{"a":1}'), ('null', NULL), ('bad', '{oops');
`)
	row, _ := jsonx.AsObject(parseJSON(t, `{"availableModels":[{"id":"m","capabilityOverrides":{"contextWindow":1000000}}]}`))
	window := func(thread string) any {
		list, _ := ForChat(context.Background(), db, thread, row, "p", "m").Val("availableModels").([]any)
		m, _ := jsonx.AsObject(list[0])
		caps, _ := jsonx.AsObject(m.Val("capabilityOverrides"))
		return caps.Val("contextWindow")
	}
	for thread, want := range map[string]any{"own": 200000.0, "auto": nil, "none": 1000000.0, "null": 1000000.0, "bad": 1000000.0, "gone": 1000000.0, "": 1000000.0} {
		if got := window(thread); got != want {
			t.Errorf("%q: %v, want %v", thread, got, want)
		}
	}
}
