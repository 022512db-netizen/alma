//go:build darwin

package app

import "testing"

func TestBpPipMacWindowNilSafe(t *testing.T) {
	bpPipApplyMacWindow(nil, nil, false)
	bpPipApplyMacWindow(nil, nil, true)
	bpPipSyncMacAttach(nil, nil, false)
	bpPipSyncMacAttach(nil, nil, true)
	if bpPipMacAttached(nil, nil) {
		t.Fatal("nil windows reported attached")
	}
}

func TestBpPipAttachDecision(t *testing.T) {
	cases := []struct {
		name                           string
		pVis, wVis, sameScreen, linked bool
		want                           int
	}{
		{"visible same screen unattached -> attach", true, true, true, false, 1},
		{"visible same screen already attached -> noop", true, true, true, true, 0},
		{"dragged to second display while attached -> detach", true, true, false, true, -1},
		{"on second display unattached -> noop", true, true, false, false, 0},
		{"parent hidden while unattached -> do not attach", false, true, true, false, 0},
		{"parent hidden while attached on same screen -> keep link", false, true, true, true, 0},
		{"pip hidden while unattached -> do not attach", true, false, true, false, 0},
	}
	for _, tc := range cases {
		if got := bpPipAttachDecision(tc.pVis, tc.wVis, tc.sameScreen, tc.linked); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}
