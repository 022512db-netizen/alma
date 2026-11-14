//go:build e2e

package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EThreadLoading: a thread that won't load says so — still loading,
// then what happened with Retry — instead of an endless spinner.
func TestE2EThreadLoading(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })

	// A thread whose fetch hasn't landed: point the client at a server that
	// never answers.
	stall := a.client.Base
	a.client.Base = "http://10.255.255.1:9"
	a.navigate("stuck-thread")
	ts := a.state("stuck-thread")
	ts.slow = true
	p.until(t, "spinner", 5*time.Second, tt, func() bool { return tt.HasText("Still loading this conversation") })
	shot(t, tt, "tl-1-still-loading")
	ts.gaveUp, ts.fetching = true, 0
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		p.until(t, "failed", 5*time.Second, tt, func() bool { return tt.HasText("Couldn't load this conversation") })
		name := "light"
		if dark {
			name = "dark"
		}
		shot(t, tt, "tl-2-failed-"+name)
	}
	if !tt.HasText("Alma's server didn't answer in time.") {
		t.Fatalf("no reason: %v", tt.Texts())
	}
	a.client.Base = stall
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	if ts.gaveUp {
		t.Fatal("Retry did not reset the pane")
	}
}
