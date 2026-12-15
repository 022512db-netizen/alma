//go:build windows

package d3d11

import "testing"

func TestReadyWaitsOnUnreadyLatency(t *testing.T) {
	var r Renderer
	r.SetPost(func(fn func()) { fn() })

	// Without a waitable handle, Ready returns true immediately.
	if !r.Ready(func() {}) {
		t.Fatal("Ready returned false without waitable latency handle")
	}

	// With a token already acquired, Ready returns true without waiting.
	r.lat.handle = 1
	r.lat.token = true
	if !r.Ready(func() {}) {
		t.Fatal("Ready returned false when latency token is available")
	}

	// With a lapsed token (previous wait timed out while occluded), Ready
	// returns true so fallback presentation proceeds without double-waiting.
	r.lat.token = false
	r.lat.lapsed = true
	if !r.Ready(func() {}) {
		t.Fatal("Ready returned false when latency token is lapsed")
	}

	// While pending or refreshing, Ready defers and records wake.
	woke := false
	r.pending = true
	if r.Ready(func() { woke = true }) {
		t.Fatal("Ready returned true while pending")
	}
	// readyWoke must ignore a stale post while pending or while another wait is in flight.
	r.readyWoke()
	if woke {
		t.Fatal("readyWoke fired while pending")
	}
	r.pending = false
	r.lat.token, r.lat.lapsed, r.lat.waiting = false, false, true
	r.readyWoke()
	if woke {
		t.Fatal("readyWoke fired while latency token was not ready")
	}
	// Once latency token is ready, readyWoke invokes the recorded callback.
	r.lat.waiting, r.lat.token = false, true
	r.readyWoke()
	if !woke {
		t.Fatal("readyWoke did not invoke recorded callback when latency became ready")
	}
}
