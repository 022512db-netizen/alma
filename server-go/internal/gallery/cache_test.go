package gallery

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// serve runs GET target (with header hd set when not empty); a path no
// Go route matches is Node's too.
func serve(reg *router.Registry, target, hd string) error {
	req := httptest.NewRequest("GET", target, nil)
	if hd != "" {
		req.Header.Set(hd, "x")
	}
	rt := reg.Lookup(req)
	if rt == nil {
		return httpx.ErrDefer
	}
	return rt.Handler(httptest.NewRecorder(), req, nil, false)
}

func TestCache(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, "gallery_cache")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a.png"), []byte("PNG!"), 0o644)
	os.WriteFile(filepath.Join(dir, "sub", "b.webp"), []byte("W"), 0o644)
	os.WriteFile(filepath.Join(dir, "c.PNG"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "d.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, ".hidden.png"), []byte("x"), 0o644)
	reg := router.New("")
	RegisterCache(reg, data)

	rec, err := routetest.Do(t, reg, "GET", "/api/gallery/cache/a.png", "")
	if err != nil || rec.Code != 200 || rec.Body.String() != "PNG!" {
		t.Fatal(err, rec.Code, rec.Body.String())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "public, max-age=86400" || h.Get("Content-Length") != "4" || h.Get("Accept-Ranges") != "bytes" || h.Get("ETag") == "" || h.Get("Last-Modified") == "" {
		t.Fatal(h)
	}
	if rec, err := routetest.Do(t, reg, "GET", "/api/gallery/cache/sub/b.webp?v=1", ""); err != nil || rec.Code != 200 || rec.Body.String() != "W" {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/api/gallery/cache/missing.png",
		"/api/gallery/cache/c.PNG",
		"/api/gallery/cache/d.txt",
		"/api/gallery/cache/.hidden.png",
		"/api/gallery/cache/sub",
		"/api/gallery/cache/sub/",
		"/api/gallery/cache/sub//b.webp",
		"/api/gallery/cache/sub/./b.webp",
		"/api/gallery/cache/sub/../a.png",
		"/api/gallery/cache/a%2epng",
		"/api/gallery/cache/a.png%00",
		"/api/gallery/cache/x:a.png",
	} {
		if err := serve(reg, p, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: want defer, got %v", p, err)
		}
	}
}

func TestCacheConditionalDefers(t *testing.T) {
	data := t.TempDir()
	os.MkdirAll(filepath.Join(data, "gallery_cache"), 0o755)
	os.WriteFile(filepath.Join(data, "gallery_cache", "a.png"), []byte("x"), 0o644)
	reg := router.New("")
	RegisterCache(reg, data)
	// G234: send's 304/200 for validators is Go's; a precondition, a range
	// on a stale answer and a date Go cannot read stay Node's.
	for _, hd := range []string{"If-Modified-Since", "Range", "If-Match", "If-Unmodified-Since"} {
		if err := serve(reg, "/api/gallery/cache/a.png", hd); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: want defer, got %v", hd, err)
		}
	}
	for _, hd := range []string{"If-None-Match", "If-Range"} {
		if err := serve(reg, "/api/gallery/cache/a.png", hd); err != nil {
			t.Errorf("%s: want Go's 200, got %v", hd, err)
		}
	}
	t.Setenv("ALMA_NODE_FILE_CONDITIONAL", "1")
	for _, hd := range []string{"If-None-Match", "If-Range"} {
		if err := serve(reg, "/api/gallery/cache/a.png", hd); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("kill switch %s: want defer, got %v", hd, err)
		}
	}
}
