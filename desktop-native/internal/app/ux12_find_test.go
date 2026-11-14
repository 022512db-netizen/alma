package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestUx12FindRanges(t *testing.T) {
	got := findRanges("Deploy the deploy; DEPLOYMENT 部署部署", "deploy")
	if len(got) != 3 || got[0] != [2]int{0, 6} || got[2] != [2]int{19, 25} {
		t.Fatalf("ranges = %v", got)
	}
	if got := findRanges("部署部署", "部署"); len(got) != 2 || got[1] != [2]int{2, 4} {
		t.Fatalf("cjk = %v", got)
	}
	if findRanges("aaa", "") != nil {
		t.Fatal("an empty query matched")
	}
}

// findSeed is a thread of turns turns, each answer naming the deploy twice.
func findSeed(turns int) (*App, *threadState) {
	a, ts := liveApp()
	for i := 0; i < turns; i++ {
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("u%d", i), "user", fmt.Sprintf("Question %d about the deploy?", i), 2*i)))
		a.handleEvent(ev("message_added", mustMsg(fmt.Sprintf("a%d", i), "assistant",
			fmt.Sprintf("Answer %d. The **deploy** runs at night.\n\nLorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor.\n\n- Check the Deploy log after.", i), 2*i+1)))
	}
	return a, ts
}

func TestUx12FindBar(t *testing.T) {
	a, ts := findSeed(20)
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)
	if !a.findKey(false) || !a.find.open {
		t.Fatal("the search key did not open the bar in a thread")
	}
	frames(2)
	tt.Type("deploy")
	frames(3)
	if n := len(a.find.hits); n != 60 {
		t.Fatalf("hits = %d, want 60", n)
	}
	if !tt.HasText("Find in thread") && !tt.HasText(fmt.Sprintf("%d/60", a.find.idx+1)) {
		t.Fatalf("no bar: %q", tt.Texts())
	}
	// Back to the first: the list shows the top.
	for a.find.idx != 0 {
		a.findStep(ts, -1)
	}
	a.findStep(ts, -1) // wraps to the last
	if a.find.idx != 59 {
		t.Fatalf("wrap: idx %d", a.find.idx)
	}
	a.findStep(ts, 1)
	frames(6)
	if first, _ := ts.list.Visible(); first != 0 {
		t.Fatalf("the first match is not in view: first row %d", first)
	}
	if a.find.reveal {
		t.Error("the current match never built")
	}
	// Step to a match far down: its message comes into view.
	for i := 0; i < 45; i++ {
		a.findStep(ts, 1)
	}
	frames(8)
	h := a.find.hits[a.find.idx]
	if first, last := ts.list.Visible(); h.row < first || h.row > last {
		t.Fatalf("match row %d not in view [%d, %d]", h.row, first, last)
	}
	// Again with the field focused: on to the search of every chat.
	if !a.findKey(true) || a.find.open || !a.pal.open || a.pal.query != "deploy" {
		t.Fatalf("escalate: find %v palette %v %q", a.find.open, a.pal.open, a.pal.query)
	}
	a.closePalette()
	// On the home page the key is the palette's.
	a.current = ""
	if a.findKey(false) {
		t.Fatal("the bar opened without a thread")
	}
}

func TestUx12FindNoMatch(t *testing.T) {
	a, _ := findSeed(2)
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	a.findOpen()
	tt.Frame()
	tt.Type("kubernetes")
	tt.Frame()
	tt.Frame()
	if len(a.find.hits) != 0 || !tt.HasText("0/0") {
		t.Fatalf("hits %d texts %q", len(a.find.hits), tt.Texts())
	}
}
