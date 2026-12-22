package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// gwLbCloseCounter swaps the viewer's close for a count, there being no
// window in a test.
func gwLbCloseCounter(t *testing.T) *int {
	t.Helper()
	n := 0
	old := gwLbClose
	gwLbClose = func(*App) { n++ }
	t.Cleanup(func() { gwLbClose = old })
	return &n
}

// TestGwLightboxBackdropCloses: a click (a tap) on the dark around the
// picture closes the viewer, one on the picture or one that ends a pan
// does not, and the header has a close button — the web UI and a phone's
// browser have no window controls and no Esc (Discord: yuancjun).
func TestGwLightboxBackdropCloses(t *testing.T) {
	a, tt := gwAnnoTestLightbox(t)
	n := gwLbCloseCounter(t)
	a.gw().lb.scale = 1 // as gwOpenLightboxFull opens it
	gwAnnoSettle(tt)
	// Leave annotate mode for the plain viewer.
	tt.Key(0, ui.KeyEscape)
	gwAnnoSettle(tt)
	if *n != 0 {
		t.Fatalf("Esc in annotate mode opened from the viewer closed it")
	}
	if _, ok := tt.Find("Close (Esc)"); !ok {
		t.Fatalf("no close button in the header: %q", tt.Texts())
	}
	// The picture (400×300) sits in the middle of the 1000×700 window.
	tt.ClickAt(500, 380)
	gwAnnoSettle(tt)
	if *n != 0 {
		t.Fatalf("a click on the picture closed the viewer")
	}
	// A pan that starts and ends on the backdrop is no click.
	tt.Press(60, 380)
	for i := 1; i <= 5; i++ {
		tt.Move(60+float32(i)*8, 380)
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Release(100, 380)
	gwAnnoSettle(tt)
	if *n != 0 {
		t.Fatalf("letting go of a pan closed the viewer")
	}
	tt.ClickAt(40, 600)
	gwAnnoSettle(tt)
	if *n != 1 {
		t.Fatalf("a click on the backdrop closed the viewer %d times, want 1", *n)
	}
}

// TestGwLightboxAnnotateDirectEsc: opened straight into Annotate & Edit,
// one Esc closes the viewer; entered from the viewer, Esc goes back to it.
func TestGwLightboxAnnotateDirectEsc(t *testing.T) {
	a, tt := gwAnnoTestLightbox(t)
	n := gwLbCloseCounter(t)
	a.gw().lb.annoDirect = true
	gwAnnoSettle(tt)
	tt.Key(0, ui.KeyEscape)
	gwAnnoSettle(tt)
	if *n != 1 {
		t.Fatalf("Esc in annotate mode opened directly closed %d times, want 1", *n)
	}
}
