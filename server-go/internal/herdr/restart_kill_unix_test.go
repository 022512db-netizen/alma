//go:build !windows

package herdr

import (
	"syscall"
	"testing"
)

// killProcessGroup must refuse <= 1 (which hits own group or all processes)
// and Alma's own process group (X: @shenggxhz).
func TestKillProcessGroupRefusesInvalidAndOwnPgid(t *testing.T) {
	for _, g := range []int{-5, 0, 1, syscall.Getpgrp()} {
		if err := killProcessGroup(g, "SIGTERM"); err == nil {
			t.Fatalf("killProcessGroup(%d) unexpectedly succeeded", g)
		}
	}
}
