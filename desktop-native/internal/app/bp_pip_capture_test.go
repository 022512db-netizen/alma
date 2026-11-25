package app

import (
	"testing"

	"github.com/egoist/mygo"
)

// TestBpPipCapturableNeedsACommittedPage: the PiP mirror takes no frame
// from a tab whose web view has not shown a page yet. WebKit snapshots
// such a view (a fresh agent tab still connecting) as solid white, and the
// panel came up as a blank white window (Discord: Lifesign).
func TestBpPipCapturableNeedsACommittedPage(t *testing.T) {
	if bpPipCapturable(nil) {
		t.Fatal("no tab: capturable")
	}
	tab := &bpTab{id: "t1", url: "https://example.com/"}
	if bpPipCapturable(tab) {
		t.Fatal("a tab without a view: capturable")
	}
	tab.view = &mygo.WebView{}
	if bpPipCapturable(tab) {
		t.Fatal("a view whose first page has not committed: capturable (WebKit snapshots it white)")
	}
	tab.painted = true
	if !bpPipCapturable(tab) {
		t.Fatal("a view showing its page: not capturable")
	}
	tab.view = nil // bpDropView without the Destroy of a fake view
	(&App{}).bpDropView(tab)
	if tab.painted {
		t.Fatal("a dropped view still counts as painted: the next view would mirror white")
	}
}
