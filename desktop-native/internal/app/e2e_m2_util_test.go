//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// m2BmSettle waits (wall time) for pending beautiful-mermaid layouts,
// then lets the frame redraw on the tester's clock.
func m2BmSettle(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Advance(50 * time.Millisecond)
	deadline := time.Now().Add(20 * time.Second)
	for m2BmPending() > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	tt.Advance(200 * time.Millisecond)
}
