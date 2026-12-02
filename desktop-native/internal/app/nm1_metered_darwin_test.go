//go:build darwin

package app

import (
	"testing"
	"time"
)

// The path monitor answers: its first update comes, and a second ask is
// the cached answer.
func TestNm1MonitorAnswers(t *testing.T) {
	got := nm1MeteredNow()
	select {
	case <-nm1Known:
	case <-time.After(3 * time.Second):
		t.Fatalf("the path monitor never answered")
	}
	start := time.Now()
	if again := nm1MeteredNow(); again != got || time.Since(start) > 50*time.Millisecond {
		t.Errorf("second ask: %v in %v, first %v", again, time.Since(start), got)
	}
	t.Logf("metered: %v", got)
}
