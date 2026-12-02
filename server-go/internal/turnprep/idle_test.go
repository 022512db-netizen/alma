package turnprep

import (
	"reflect"
	"testing"
)

func TestIdleGaps(t *testing.T) {
	if g := IdleGaps(nil); !reflect.DeepEqual(g, []string{"not composed"}) {
		t.Errorf("nil: %v", g)
	}
	c := &Composed{Owned: map[string]bool{"kind": true, "tools": true}, Not: map[string]string{"goPrepare": "x", "presendInGo": "no presend", "retry": "not entered"}}
	if g := IdleGaps(c); !reflect.DeepEqual(g, []string{"presendInGo (no presend)", "retry (not entered)"}) {
		t.Errorf("gaps: %v", g)
	}
	c.ToolShellWhy = "no shell"
	if g := IdleGaps(c); len(g) != 3 || g[2] != "toolShell (no shell)" {
		t.Errorf("tool shell: %v", g)
	}
	if g := IdleGaps(&Composed{Owned: map[string]bool{}, Not: map[string]string{}}); len(g) != 0 {
		t.Errorf("whole: %v", g)
	}
}
