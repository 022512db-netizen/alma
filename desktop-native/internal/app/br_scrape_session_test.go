package app

import (
	"testing"

	"github.com/egoist/mygo"
)

// alma-releases#548: on Linux a web search's scrape must not be what opens
// the in-app browser's persistent session — WebKit aborted the app there,
// half a minute after every launch. It uses the default session until a tab
// of the browser has opened that one.
func TestBrScrapeSessionLinuxLeavesTheBrowserStoreShut(t *testing.T) {
	a := &App{}
	t.Cleanup(func() {
		bpStatesMu.Lock()
		delete(bpStates, a)
		bpStatesMu.Unlock()
	})
	if got := a.brScrapeSession("linux"); got != mygo.DefaultSession() {
		t.Fatalf("linux, browser not opened: session %q, want the default one", got.Name())
	}
	if len(a.bpS().sessions) != 0 {
		t.Fatal("the scrape made the browser's session on linux")
	}
	if got := a.brScrapeSession("darwin"); got == mygo.DefaultSession() || got.Name() != "alma-browser" {
		t.Fatalf("darwin: session %q, want alma-browser", got.Name())
	}
	a.bpS().opened = map[string]bool{"": true}
	if got := a.brScrapeSession("linux"); got.Name() != "alma-browser" {
		t.Fatalf("linux, browser opened: session %q, want alma-browser", got.Name())
	}
}
