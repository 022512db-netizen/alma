package app

import "testing"

func TestUX27AttUndo(t *testing.T) {
	a := New()
	a.cmpInit()
	k := "t1"
	for _, n := range []string{"a.png", "b.png", "c.png"} {
		a.cmpAppend(k, &cmpAtt{name: n, mediaType: "image/png", dataURL: "http://x/" + n})
	}
	a.draft[k] = "hello"
	b := a.cmp.atts[k][1]
	a.ux27RemoveAtt(k, b)
	if len(a.cmp.atts[k]) != 2 {
		t.Fatal("not removed")
	}
	if a.ux27Restore(k, "hello!") {
		t.Fatal("restored while the text differs: the text's undo goes first")
	}
	if !a.ux27Restore(k, "hello") {
		t.Fatal("not restored")
	}
	if got := a.cmp.atts[k][1]; got != b {
		t.Fatalf("restored to the wrong place: %v", got.name)
	}
	if a.ux27Restore(k, "hello") || a.cmpHasUndo(k) {
		t.Fatal("restored twice")
	}
	a.ux27RemoveAtt(k, a.cmp.atts[k][0])
	a.cmpTakeReadyAtts(k, true)
	if a.cmpHasUndo(k) {
		t.Fatal("a sent draft's removals stay")
	}
}
