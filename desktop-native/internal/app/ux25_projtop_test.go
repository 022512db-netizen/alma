package app

import (
	"reflect"
	"testing"
)

// Move to top puts the project first in ui.projectSidebarOrder, the
// others keeping their order; the first project offers nothing.
func TestUx25MoveProjectTop(t *testing.T) {
	a := New()
	a.settingsTree = map[string]any{}
	a.sb.proj.groups = []sbProjGroup{{id: "a"}, {id: "b"}, {id: "c"}}
	if !a.ux25ProjectFirst("a") || a.ux25ProjectFirst("c") {
		t.Fatal("ux25ProjectFirst")
	}
	a.ux25MoveProjectTop("c")
	u, _ := a.settingsTree["ui"].(map[string]any)
	got, _ := u["projectSidebarOrder"].([]any)
	if want := []any{"c", "a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	if o := a.sbProjOrder(); !reflect.DeepEqual(o, []string{"c", "a", "b"}) {
		t.Fatalf("sbProjOrder %v", o)
	}
}
