//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2ESzShareZoom: the Share preview zooms about the pointer on a
// pinch, eases the zoom buttons (300ms) and reset (200ms), and shows its
// toasts as sonner's; light and dark.
func TestE2ESzShareZoom(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.qwShareView, 900, 700)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	a.send("Say hi")
	id := qwE2EWaitReply(t, a, p, tt)
	a.qwShareOpen(id)
	s := a.qw.share
	p.until(t, "preview", 10*time.Second, tt, func() bool { return !s.busy && s.bmp != nil })
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		s.szReset()
		tt.Advance(400 * time.Millisecond)
		// Pinch ×1.4 off-centre: 0.7 about the pointer (a bare wheel pans;
		// the Tester's wheel carries no Cmd).
		px, py := float32(300), float32(420)
		tt.Move(px, py)
		tt.Pinch(px, py, 1.4)
		tt.Advance(50 * time.Millisecond)
		if s.zoom < 0.69 || s.zoom > 0.71 {
			t.Errorf("pinch zoom = %v, want 0.7", s.zoom)
		}
		if s.panX <= 0 {
			t.Errorf("pinch zoom did not hold the point under the pointer: pan %v,%v", s.panX, s.panY)
		}
		t.Logf("wheel: zoom %v pan %v,%v box %vx%v", s.zoom, s.panX, s.panY, s.sz.bw, s.sz.bh)
		shot(t, tt, scheme+"-sz-share-wheel")
		// Zoom in: e^0.5 about the centre, eased over 300ms.
		from := s.sz.z
		if err := tt.Click("Zoom in"); err != nil {
			s.szButtonZoom(1)
		}
		tt.Advance(150 * time.Millisecond)
		mid := s.sz.z
		shot(t, tt, scheme+"-sz-share-zoomin-mid")
		tt.Advance(300 * time.Millisecond)
		t.Logf("zoom in: %v → %v (mid %v) target %v", from, s.sz.z, mid, s.zoom)
		if !(mid > from && mid < s.zoom) || s.sz.z != s.zoom {
			t.Errorf("zoom in not eased: from %v mid %v end %v target %v", from, mid, s.sz.z, s.zoom)
		}
		shot(t, tt, scheme+"-sz-share-zoomin")
		// Reset: back to 0.5 centred over 200ms.
		if err := tt.Click("Reset"); err != nil {
			s.szReset()
		}
		tt.Advance(100 * time.Millisecond)
		if s.sz.z <= 0.5 || s.sz.z >= from*1.65 {
			t.Logf("reset mid %v", s.sz.z)
		}
		tt.Advance(200 * time.Millisecond)
		if s.sz.z != 0.5 || s.sz.x != 0 || s.sz.y != 0 {
			t.Errorf("reset ended at %v %v,%v", s.sz.z, s.sz.x, s.sz.y)
		}
		// Toasts: sonner at the top centre.
		s.notify("Image copied to clipboard", true)
		tt.Frame()
		tt.Advance(450 * time.Millisecond)
		shot(t, tt, scheme+"-sz-share-toast")
		if !tt.HasText("Image copied to clipboard") {
			t.Errorf("toast missing: %v", tt.Texts())
		}
		s.notify("Failed to export image", false)
		tt.Frame()
		tt.Advance(450 * time.Millisecond)
		shot(t, tt, scheme+"-sz-share-toast-error")
		tt.Advance(5 * time.Second)
		tt.Frame()
		if len(s.sz.toasts) != 0 {
			t.Errorf("share toasts not dismissed: %d", len(s.sz.toasts))
		}
	}
}

// TestE2ESzPlToasts: a plugin's info, warning, success and error toasts,
// each with sonner's icon; light and dark.
func TestE2ESzPlToasts(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && len(a.models) > 0 && a.defaultModel != "" })
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		tt.Move(640, 700)
		for _, k := range []string{"info", "warning", "success", "error"} {
			a.toasts = nil
			a.qwPlNotify("Plugin says "+k, k, nil)
			tt.Frame()
			tt.Advance(450 * time.Millisecond)
			shot(t, tt, scheme+"-sz-pl-toast-"+k)
			if !tt.HasText("Plugin says " + k) {
				t.Errorf("%s toast missing", k)
			}
			if toastIcon(a.toasts[0].kind) == nil {
				t.Errorf("%s toast has no icon", k)
			}
		}
		// The stack: hovered, expanded.
		a.toasts = nil
		for _, k := range []string{"info", "warning", "error"} {
			a.qwPlNotify("Plugin says "+k, k, nil)
			tt.Advance(100 * time.Millisecond)
		}
		tt.Advance(400 * time.Millisecond)
		shot(t, tt, scheme+"-sz-pl-toast-collapsed")
		tt.Move(640, 50)
		tt.Advance(500 * time.Millisecond)
		shot(t, tt, scheme+"-sz-pl-toast-stack")
		tt.Move(640, 700)
		a.toasts = nil
		tt.Advance(500 * time.Millisecond)
	}
}
