package app

import "testing"

// ⌘⇧T brings closed tabs back newest first, in front, with their
// environment; the fresh blank tab a last close leaves takes the first.
func TestUx16ReopenClosedTab(t *testing.T) {
	a, _ := liveApp()
	w := &bpWs{}
	one := a.bpOpenURL(w, "https://one.test/", "user")
	one.title = "One"
	two := a.bpBlank("env-b")
	two.url, two.title = "https://two.test/", "Two"
	w.tabs, w.active = append(w.tabs, two), two.id

	a.bpClose(w, one.id)
	a.bpClose(w, two.id) // the last: a blank tab is put in
	if len(w.tabs) != 1 || w.activeTab().url != "" {
		t.Fatalf("after closing: %d tabs, active %q", len(w.tabs), w.activeTab().url)
	}
	// The newest is Two, in env-b: the default-env blank tab can't take it.
	if !a.bpReopen(w) {
		t.Fatal("nothing reopened")
	}
	if at := w.activeTab(); at.url != "https://two.test/" || at.title != "Two" || at.envID != "env-b" || len(w.tabs) != 2 {
		t.Fatalf("reopened %+v, %d tabs", at, len(w.tabs))
	}
	// One goes into the blank tab once it is in front.
	w.active = w.tabs[0].id
	a.bpReopen(w)
	if at := w.activeTab(); at.url != "https://one.test/" || len(w.tabs) != 2 {
		t.Fatalf("second reopen %+v, %d tabs", at, len(w.tabs))
	}
	if a.bpReopen(w) {
		t.Fatal("reopened with none left")
	}

	// A blank tab isn't kept; a deleted environment's tabs are forgotten.
	blank := a.bpBlank("")
	w.tabs = append(w.tabs, blank)
	a.bpClose(w, blank.id)
	x := a.bpBlank("env-c")
	x.url = "https://x.test/"
	w.tabs = append(w.tabs, x)
	a.bpClose(w, x.id)
	w.forgetEnv("env-c")
	if len(w.closed) != 0 {
		t.Fatalf("closed %+v", w.closed)
	}
	for i := 0; i < bpClosedMax+5; i++ {
		w.remember(&bpTab{url: "https://n.test/"})
	}
	if len(w.closed) != bpClosedMax {
		t.Fatalf("kept %d", len(w.closed))
	}
}
