package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A scheduled task moves into any other conversation the sidebar lists,
// found by its title (after T3Code #31379).
func TestCronMoveTargets(t *testing.T) {
	a := &App{}
	for _, id := range []string{"a", "b", "c"} {
		a.threads = append(a.threads, api.Thread{ID: id, Title: "Chat " + id})
	}
	ids := func(ts []*api.Thread) (out []string) {
		for _, t := range ts {
			out = append(out, t.ID)
		}
		return
	}
	if got := ids(a.cronMoveTargets("b", "")); len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("targets %v, want [a c]", got)
	}
	if got := ids(a.cronMoveTargets("b", " CHAT c")); len(got) != 1 || got[0] != "c" {
		t.Fatalf("search targets %v, want [c]", got)
	}
}

// The main chat is the picker's own first row (a job moved there follows
// whichever chat is main), so it is not listed again among the others; a
// main-session job with no chat opens the main chat, and a job whose chat
// was deleted has no Open button (Discord: humorce).
func TestCronMainChat(t *testing.T) {
	a := &App{}
	for _, id := range []string{"m", "a", "b"} {
		a.threads = append(a.threads, api.Thread{ID: id, Title: "Chat " + id})
	}
	a.sb.pers.id = "m"
	if got := a.cronMoveTargets("a", ""); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("targets %v, want [b]", got)
	}
	cases := []struct {
		j    api.CronJob
		want string
	}{
		{api.CronJob{ExecutionMode: "main"}, "m"},
		{api.CronJob{ExecutionMode: "main", Payload: api.CronJobPayload{ThreadID: "a"}}, "a"},
		{api.CronJob{ExecutionMode: "main", Payload: api.CronJobPayload{ThreadID: "gone"}}, ""},
		{api.CronJob{ExecutionMode: "isolated"}, ""},
		{api.CronJob{ExecutionMode: "isolated", Payload: api.CronJobPayload{SourceThreadID: "gone"}}, ""},
	}
	for i, c := range cases {
		if got := a.cronOpenThread(c.j); got != c.want {
			t.Errorf("case %d: open %q, want %q", i, got, c.want)
		}
	}
}
