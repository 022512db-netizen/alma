package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestHiddenFromThreadList(t *testing.T) {
	pa := "app1"
	cases := []struct {
		name string
		t    api.Thread
		want bool
	}{
		{"plain", api.Thread{ID: "a", Title: "Hello"}, false},
		{"cron meta", api.Thread{ID: "b", Title: "Run", Metadata: json.RawMessage(`{"isCron":true}`)}, true},
		{"cron false", api.Thread{ID: "c", Title: "Run", Metadata: json.RawMessage(`{"isCron":false}`)}, false},
		{"legacy title", api.Thread{ID: "d", Title: "⏰ Cron: daily"}, true},
		{"team channel", api.Thread{ID: "e", Metadata: json.RawMessage(`{"teamChannel":{"id":"x"}}`)}, true},
		{"prompt app", api.Thread{ID: "f", PromptAppID: &pa}, true},
	}
	for _, c := range cases {
		if got := hiddenFromThreadList(c.t); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestMergeThreadMetaSkipsCron(t *testing.T) {
	a := &App{goneThreads: map[string]bool{}}
	a.mergeThreadMeta(api.Thread{ID: "cron1", Title: "Routine", Metadata: json.RawMessage(`{"isCron":true}`)})
	if len(a.threads) != 0 {
		t.Fatalf("cron run thread inserted into sidebar list: %+v", a.threads)
	}
	a.mergeThreadMeta(api.Thread{ID: "t1", Title: "Chat"})
	if len(a.threads) != 1 {
		t.Fatalf("normal thread not inserted")
	}
}
