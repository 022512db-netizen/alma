//go:build e2e

package app

import (
	"strconv"
	"testing"
	"time"
)

// On Windows the herdr chat's header, up in the window's top strip, keeps
// its tools clear of the window's minimize/maximize/close (Discord: 羡鱼:
// the dock's tools and the board ran under them).
var hdcE2EChrome bool

func TestE2EHdcHeaderClearsWindowControls(t *testing.T) {
	defer func(g string) { gwmGOOS = g }(gwmGOOS)
	gwmGOOS = "windows"
	hdcE2EDock, hdcE2EBar, hdcE2EChrome = true, true, true
	t.Cleanup(func() { hdcE2EDock, hdcE2EBar, hdcE2EChrome = false, false, false })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	for _, w := range []int{1100, 1440} {
		tt.SetSize(w, 800)
		e.until(t, "transcript", func() bool { return tt.HasText("Keep the ledger merge-only") })
		tt.Move(float32(w)/2, 5)
		e.idle(900 * time.Millisecond)
		shot(t, tt, "hdc-winctl-"+strconv.Itoa(w))
		min, ok := tt.Find("Minimize")
		if !ok {
			t.Fatal("no window controls on Windows")
		}
		if len(tbStripRects) == 0 {
			t.Fatal("no dock tools in the header")
		}
		for _, r := range tbStripRects {
			if r.X+r.W > min.X {
				t.Errorf("w %d: a header tool %+v runs under the window controls from x=%.1f", w, r, min.X)
			}
		}
	}
}
