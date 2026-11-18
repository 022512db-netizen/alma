package app

import "testing"

func TestMsgImgBoxKeepsTallImagesVisible(t *testing.T) {
	for _, tc := range []struct {
		w, h, maxH, ww, wh float32
		sliver             bool
	}{
		{800, 600, 720, 800, 600, false},     // under the cap
		{1000, 1000, 480, 480, 480, false},   // scaled, wide enough
		{1080, 20000, 480, 96, 480, true},    // a long screenshot
		{40, 2000, 480, 40, 480, true},       // narrow by nature: its own width
		{1080, 20000, 0, 1080, 20000, false}, // no cap
	} {
		w, h, s := msgImgBox(tc.w, tc.h, tc.maxH)
		if w != tc.ww || h != tc.wh || s != tc.sliver {
			t.Errorf("%v×%v cap %v: got %v×%v %v", tc.w, tc.h, tc.maxH, w, h, s)
		}
	}
}
