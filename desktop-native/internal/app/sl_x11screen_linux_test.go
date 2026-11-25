//go:build linux

package app

import (
	"bytes"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

// The capture host has /screen/shot on Linux (screen-linux.ts asks it
// headless), and no input or window routes: xdotool drives the input.
func TestSlxRoutes(t *testing.T) {
	mux := http.NewServeMux()
	slwRoutes(mux)
	for _, c := range []struct {
		path string
		want bool
	}{{"/screen/shot", true}, {"/screen/input", false}, {"/screen/windows", false}, {"/screen/focus", false}} {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, c.path, nil))
		if (pattern != "") != c.want {
			t.Errorf("%s: registered %q, want %v", c.path, pattern, c.want)
		}
	}
}

// The structs read out of Xlib's memory have C's layout (LP64).
func TestSlxStructLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("LP64 only")
	}
	var xi slxImage
	var ci slxCursorImage
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"XImage.data", unsafe.Offsetof(xi.Data), 16},
		{"XImage.byte_order", unsafe.Offsetof(xi.ByteOrder), 24},
		{"XImage.bytes_per_line", unsafe.Offsetof(xi.BytesPerLine), 44},
		{"XImage.bits_per_pixel", unsafe.Offsetof(xi.BitsPerPixel), 48},
		{"XImage.red_mask", unsafe.Offsetof(xi.RedMask), 56},
		{"XImage.blue_mask", unsafe.Offsetof(xi.BlueMask), 72},
		{"XFixesCursorImage.cursor_serial", unsafe.Offsetof(ci.Serial), 16},
		{"XFixesCursorImage.pixels", unsafe.Offsetof(ci.Pixels), 24},
	} {
		if c.got != c.want {
			t.Errorf("%s at %d, want %d", c.name, c.got, c.want)
		}
	}
}

// TestSlxLive grabs the X display ($DISPLAY) through the route, as
// screen-linux.ts does. Set ALMA_SLX_LIVE to a folder for the shots.
func TestSlxLive(t *testing.T) {
	dir := os.Getenv("ALMA_SLX_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLX_LIVE not set")
	}
	mux := http.NewServeMux()
	slwRoutes(mux)
	for _, c := range []struct {
		name string
		body string
	}{
		{"full", `{"maxWidth":0,"quality":0.55,"cursor":true}`},
		{"1280", `{"maxWidth":1280,"quality":0.55,"cursor":true}`},
		{"nocursor", `{"maxWidth":1280,"quality":0.55,"cursor":false}`},
		{"gone-display", `{"displayId":99,"maxWidth":800,"quality":0.4,"cursor":true}`},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/screen/shot", strings.NewReader(c.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("%s: not a JPEG: %v", c.name, err)
		}
		if w, h := rec.Header().Get("X-Width"), rec.Header().Get("X-Height"); w == "" || h == "" {
			t.Fatalf("%s: no size headers", c.name)
		}
		t.Logf("%s: %d×%d (X-Width %s, X-Height %s), %d bytes, cursor %v", c.name, cfg.Width, cfg.Height,
			rec.Header().Get("X-Width"), rec.Header().Get("X-Height"), rec.Body.Len(), slx.fixes)
		if err := os.WriteFile(filepath.Join(dir, c.name+".jpg"), rec.Body.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
