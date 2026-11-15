package app

import (
	"strings"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx41TurnIntoProjectOffer(t *testing.T) {
	sp := func(s string) *string { return &s }
	a := &App{generating: map[string]bool{}}
	tmp := api.Thread{ID: "t", Title: "Build a tiny site", WorkspaceID: sp("hidden")}
	if a.ux41Offer(&tmp) {
		t.Fatal("offered before the projects are known")
	}
	a.sb.workspaces = []api.Workspace{
		{ID: "p", Name: "Proj"},
		{ID: "shown", Name: "Temp Workspace", IsTemporary: true},
		{ID: "wt", Name: "wt", IsTemporary: true, IsWorktree: true},
	}
	cases := []struct {
		ws   *string
		want bool
	}{{sp("hidden"), true}, {sp("shown"), true}, {sp("p"), false}, {sp("wt"), false}, {nil, false}, {sp(""), false}}
	for _, c := range cases {
		th := api.Thread{ID: "x", Title: "X", WorkspaceID: c.ws}
		if got := a.ux41Offer(&th); got != c.want {
			t.Fatalf("ws %v: offer %v, want %v", c.ws, got, c.want)
		}
	}
	ux41Busy["hidden"] = true
	if a.ux41Offer(&tmp) {
		t.Fatal("offered while it is being turned")
	}
	delete(ux41Busy, "hidden")
	if n := ux41Name(&tmp); n != "Build a tiny site" {
		t.Fatalf("name %q", n)
	}
	long := api.Thread{Title: strings.Repeat("word ", 30)}
	if n := ux41Name(&long); len([]rune(n)) > 41 {
		t.Fatalf("name not clipped: %q", n)
	}
}
