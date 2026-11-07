package app

import (
	"os"
	"path/filepath"
	"testing"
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
