package app

import (
	"reflect"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The empty palette leads with the threads just visited, newest first,
// then the sidebar's; never the open one, never more than five.
func TestUx6RecentThreads(t *testing.T) {
	a := &App{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		a.threads = append(a.threads, api.Thread{ID: id, Title: id})
	}
	a.navBack = []string{"", "c", "/settings", "e", "c", "gone"}
	a.current = "e"
	var got []string
	for _, r := range a.ux6RecentThreads() {
		got = append(got, r.id)
	}
	if want := []string{"c", "a", "b", "d", "f"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	a.pal.query = ""
	g := a.paletteGroupsBuild(false)
	if len(g) == 0 || g[0].heading != ux6RecentHeading() || g[0].rows[0].thread.id != "c" {
		t.Fatalf("first group %+v", g[0])
	}
	a.pal.query = "zz"
	for _, gr := range a.paletteGroupsBuild(false) {
		if gr.heading == ux6RecentHeading() {
			t.Fatal("recent threads shown with a query")
		}
	}
}
