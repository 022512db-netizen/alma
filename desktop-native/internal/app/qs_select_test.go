package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQsLineEdges(t *testing.T) {
	code := "func main() {\n\tfmt.Println(\"q\")  \n}"
	for _, c := range []struct {
		text string
		at   int
		want string
	}{
		{code, 18, `fmt.Println("q")`}, // inside the indented line, without its indent or trailing blanks
		{code, 2, "func main() {"},
		{code, len([]rune(code)), "}"},
		{"我发现对话里的选中回复批注能力经常失效。", 3, "我发现对话里的选中回复批注能力经常失效。"}, // prose: the paragraph
		{"one\n\nthree", 4, ""},
	} {
		a, b := qsLineEdges(c.text, c.at)
		if got := string([]rune(c.text)[a:b]); got != c.want {
			t.Errorf("qsLineEdges(%q, %d) = %q, want %q", c.text, c.at, got, c.want)
		}
	}
}

func TestMsgSelPillPlace(t *testing.T) {
	list := ui.Rect{X: 260, Y: 47, W: 1000, H: 640}
	// Over the line it was let go on, centred on the pointer.
	left, top, below := msgSelPillPlace(600, 300, 200, 26, 1280, 820, list)
	if below || left != 500 || top != 300-10-msgSelGap-26 {
		t.Errorf("mid list: %v %v %v", left, top, below)
	}
	// No room above the list's top: below the line.
	_, top, below = msgSelPillPlace(600, 60, 200, 26, 1280, 820, list)
	if !below || top != 60+10+msgSelGap {
		t.Errorf("at the top: %v %v", top, below)
	}
	// Whole inside the window at its right edge.
	left, _, _ = msgSelPillPlace(1275, 300, 200, 26, 1280, 820, list)
	if left != 1280-msgSelEdge-200 {
		t.Errorf("right edge: %v", left)
	}
}

func TestMsgSelInList(t *testing.T) {
	list := ui.Rect{X: 0, Y: 47, W: 1000, H: 600}
	if !msgSelInList(ui.Rect{Y: 300, H: 20}, list) || msgSelInList(ui.Rect{Y: 10, H: 20}, list) || msgSelInList(ui.Rect{Y: 700, H: 20}, list) {
		t.Error("msgSelInList")
	}
	if !msgSelInList(ui.Rect{Y: 10, H: 20}, ui.Rect{}) {
		t.Error("no list noted: shown")
	}
}

func TestMsgSelSigIgnoresGrowth(t *testing.T) {
	sel := ui.TextSelection{Scope: 1, Parts: []ui.SelectedText{{ID: 2, Text: "hello world", Start: 0, End: 5}}}
	grown := sel
	grown.Parts = []ui.SelectedText{{ID: 2, Text: "hello world and more", Start: 0, End: 5}}
	if msgSelSig(sel) != msgSelSig(grown) {
		t.Error("a paragraph growing past the selection changed its signature")
	}
	changed := sel
	changed.Parts = []ui.SelectedText{{ID: 2, Text: "jello world", Start: 0, End: 5}}
	if msgSelSig(sel) == msgSelSig(changed) {
		t.Error("the selected text changed, its signature did not")
	}
}
