//go:build darwin

package app

import "testing"

// The IOKit and CoreFoundation symbols resolve and the call returns.
func TestFa6WakeDisplayNowLoads(t *testing.T) {
	fa6WakeDisplayNow()
	if wakeDeclare == nil || wakeStrMake == nil {
		t.Fatal("IOPMAssertionDeclareUserActivity did not load")
	}
}
