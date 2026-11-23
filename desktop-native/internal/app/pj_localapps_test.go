package app

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestPjFilterAppsDropsClutter(t *testing.T) {
	got := pjFilterApps([]mygo.InstalledApp{
		{Name: "Claude", Path: `shell:AppsFolder\claude`},
		{Name: "Uninstall Foo", Path: "a"},
		{Name: "卸载 微信", Path: "b"},
		{Name: "Foo Help", Path: "c"},
		{Name: "claude", Path: "d"}, // the same name twice: the first stays
		{Name: "  ", Path: "e"},
		{Name: "NoPath"},
		{Name: "Help Desk", Path: "f"},
	})
	want := []string{"Claude", "Help Desk"}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %v", got, want)
	}
	for i, w := range want {
		if got[i].Name != w {
			t.Errorf("%d: %q, want %q", i, got[i].Name, w)
		}
	}
}
