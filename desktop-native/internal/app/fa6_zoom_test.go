package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFa6ZoomNext(t *testing.T) {
	for _, c := range []struct {
		cur  float64
		dir  int
		want float64
	}{{1, 1, 1.1}, {1.1, 1, 1.25}, {1, -1, 0.9}, {0.25, -1, 0.25}, {5, 1, 5}, {1.2, 1, 1.25}, {1.2, -1, 1.1}, {3, 0, 1}} {
		if got := fa6ZoomNext(c.cur, c.dir); got != c.want {
			t.Errorf("fa6ZoomNext(%v, %d) = %v, want %v", c.cur, c.dir, got, c.want)
		}
	}
}

func TestFa6ZoomLevelFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "native-zoom")
	defer func(f func() string) { fa6ZoomFile = f; fa6ZoomReset() }(fa6ZoomFile)
	fa6ZoomFile = func() string { return file }
	for content, want := range map[string]float64{"1.5\n": 1.5, "x": 1, "9": 1, "0.1": 1} {
		_ = os.WriteFile(file, []byte(content), 0o600)
		fa6ZoomReset()
		if got := fa6ZoomLevel(); got != want {
			t.Errorf("%q: %v, want %v", content, got, want)
		}
	}
}

// Discord: Kayphoon — Windows (and Linux) have no application menu bar, so
// fa6ViewMenu's zoom accelerators never registered; Ctrl+=/Ctrl++/Ctrl+-/Ctrl+0
// must step and reset native UI zoom directly.
func TestFa6HandleZoomShortcuts(t *testing.T) {
	file := filepath.Join(t.TempDir(), "native-zoom")
	defer func(f func() string) { fa6ZoomFile = f; fa6ZoomReset() }(fa6ZoomFile)
	fa6ZoomFile = func() string { return file }
	fa6ZoomReset()

	a := New()
	var lastZoom float32
	tt := ui.NewTester(func(c *ui.Context) {
		a.fa6HandleZoomShortcuts(c)
		a.uiSApply(c)
		lastZoom = c.Zoom()
		ui.Box(c).Fill()
	}, 800, 600)
	tt.Frame()
	if lastZoom != 1 {
		t.Fatalf("initial zoom = %v, want 1", lastZoom)
	}

	tt.Key(ui.Cmd, ui.KeyEqual)
	if got := fa6ZoomLevel(); got != 1.1 || lastZoom != 1.1 {
		t.Fatalf("after Cmd+=: level=%v zoom=%v, want 1.1", got, lastZoom)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyEqual)
	if got := fa6ZoomLevel(); got != 1.25 || lastZoom != 1.25 {
		t.Fatalf("after Cmd+Shift+=: level=%v zoom=%v, want 1.25", got, lastZoom)
	}

	tt.Key(ui.Cmd, ui.KeyMinus)
	if got := fa6ZoomLevel(); got != 1.1 || lastZoom != 1.1 {
		t.Fatalf("after Cmd+-: level=%v zoom=%v, want 1.1", got, lastZoom)
	}

	tt.Key(ui.Cmd, ui.Key0)
	if got := fa6ZoomLevel(); got != 1 || lastZoom != 1 {
		t.Fatalf("after Cmd+0: level=%v zoom=%v, want 1", got, lastZoom)
	}
}
