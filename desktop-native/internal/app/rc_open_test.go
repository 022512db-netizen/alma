package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A remembered computer opened from Settings → Remote Access shows in
// this window's native chat; with no native chat for it, the caller falls
// back to the legacy window (X: @Kling__Lab).
func TestRcOpenHostShowsTheNativeChat(t *testing.T) {
	dir, _ := os.MkdirTemp("", "rcopen")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(dir, "prefs.json"))
	r := New()
	r.post = func(func()) {}

	// No server and no remembered list yet: nothing to show natively.
	if r.rcOpenHost("pc") {
		t.Fatal("opened a computer with no native chat")
	}
	if r.rc.sel != "" || r.rc.pending != "" {
		t.Fatalf("sel=%q pending=%q", r.rc.sel, r.rc.pending)
	}

	k := New()
	k.rc.parent, k.rc.host = r, "pc"
	k.connected, k.threadsReady = true, true
	r.rc.kids = map[string]*App{"pc": k}
	if !r.rcOpenHost("pc") {
		t.Fatal("a computer with a native chat went to the legacy window")
	}
	if r.rc.sel != "pc" || r.rcFront() != k {
		t.Fatalf("the computer's chat is not shown: sel=%q", r.rc.sel)
	}

	// From the remote chat itself (its Settings), the window's root picks.
	r.rcSelect("")
	if !k.rcOpenHost("pc") || r.rc.sel != "pc" {
		t.Fatalf("open from a remote chat: sel=%q", r.rc.sel)
	}
}

// Without a local server the wait gives up at once: client-only mode
// opens the legacy window without a pause.
func TestRcOpenHostWaitNoServer(t *testing.T) {
	r := New()
	r.post = func(fn func()) { fn() }
	if r.rcOpenHostWait("pc") {
		t.Fatal("opened natively with no server")
	}
}
