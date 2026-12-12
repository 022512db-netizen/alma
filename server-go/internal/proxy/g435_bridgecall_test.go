package proxy

import "testing"

//go:noinline
func g435Lookup() string { return BridgeCall() }

//go:noinline
func g435Mid() string { return g435Lookup() }

//go:noinline
func g435Outer() string { return g435Mid() }

// TestG435BridgeCallOutside: an address lookup with no nodebridge function
// on the stack names the frames that asked, not "<-" alone.
func TestG435BridgeCallOutside(t *testing.T) {
	if got := g435Outer(); got != "proxy.g435Mid <- proxy.g435Outer" {
		t.Fatalf("BridgeCall() = %q", got)
	}
}
