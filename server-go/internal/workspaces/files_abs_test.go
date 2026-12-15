package workspaces

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestFilesAbs(t *testing.T) {
	reg := router.New("")
	RegisterAbs(reg)
	dir := t.TempDir()
	p := filepath.Join(dir, "a.ts")
	if err := os.WriteFile(p, []byte("const x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := url.QueryEscape(p)

	w, err := routetest.Do(t, reg, "GET", "/api/files-abs?path="+q, "")
	if err != nil || w.Code != 200 {
		t.Fatalf("content: %v %d %s", err, w.Code, w.Body)
	}
	want := `{"content":"const x = 1\n","language":"typescript","size":12,"tooLarge":false,"truncated":false,"path":` + strings.ReplaceAll(`"`+p+`"`, `\`, `\\`) + `}`
	if w.Body.String() != want {
		t.Fatalf("content body %s, want %s", w.Body, want)
	}
	o := routetest.Obj(t, reg, "GET", "/api/files-abs?path="+q+"&maxBytes=5", "", 200)
	if o.Val("content") != "const" || o.Val("truncated") != true {
		t.Fatalf("maxBytes: %v", o)
	}
	for _, target := range []string{"/api/files-abs", "/api/files-abs?path=rel.txt", "/api/files-abs?path=a&path=b", "/api/files-abs-binary?path="} {
		if filepath.Separator == '\\' && strings.Contains(target, "rel.txt") {
			continue
		}
		o := routetest.Obj(t, reg, "GET", target, "", 400)
		if o.Val("error") != "Absolute file path is required" {
			t.Fatalf("%s: %v", target, o)
		}
	}
	missing := url.QueryEscape(filepath.Join(dir, "nope.txt"))
	for _, route := range []string{"/api/files-abs", "/api/files-abs-binary"} {
		o := routetest.Obj(t, reg, "GET", route+"?path="+missing, "", 404)
		if o.Val("error") != "File not found" {
			t.Fatalf("%s missing: %v", route, o)
		}
	}
	// Directories (including macOS .app bundles) answer 400 directly instead of 500 EISDIR.
	for _, route := range []string{"/api/files-abs", "/api/files-abs-binary"} {
		o := routetest.Obj(t, reg, "GET", route+"?path="+url.QueryEscape(dir), "", 400)
		if o.Val("error") != "Path is a directory" {
			t.Fatalf("%s dir: %v", route, o)
		}
	}
	// Negative maxBytes and qs-bracketed keys are Node's.
	for _, target := range []string{
		"/api/files-abs?path=" + q + "&maxBytes=-1",
		"/api/files-abs?path[a]=x&path=" + q,
	} {
		if _, err := routetest.Do(t, reg, "GET", target, ""); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: want defer, got %v", target, err)
		}
	}

	png := filepath.Join(dir, "x.png")
	if err := os.WriteFile(png, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	pq := url.QueryEscape(png)
	w, err = routetest.Do(t, reg, "GET", "/api/files-abs-binary?path="+pq, "")
	if err != nil || w.Code != 200 || w.Body.String() != "0123456789" || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("binary: %v %d %q %v", err, w.Code, w.Body, w.Header())
	}
}

func TestFilesAbsBinaryDownloadDisposition(t *testing.T) {
	reg := router.New("")
	RegisterAbs(reg)
	dir := t.TempDir()

	p := filepath.Join(dir, "报告 final.md")
	if err := os.WriteFile(p, []byte("# hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := url.QueryEscape(p)

	// Default binary preview does not force Content-Disposition: attachment.
	w, err := routetest.Do(t, reg, "GET", "/api/files-abs-binary?path="+q, "")
	if err != nil || w.Code != 200 {
		t.Fatalf("preview: %v %d", err, w.Code)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != "" {
		t.Fatalf("preview Content-Disposition = %q, want empty", cd)
	}

	// ?download=1 sets RFC 5987 Content-Disposition preserving UTF-8 filename.
	w, err = routetest.Do(t, reg, "GET", "/api/files-abs-binary?path="+q+"&download=1", "")
	if err != nil || w.Code != 200 || w.Body.String() != "# hi\n" {
		t.Fatalf("download: %v %d %q", err, w.Code, w.Body)
	}
	cd := w.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="`) || !strings.Contains(cd, `filename*=UTF-8''%E6%8A%A5%E5%91%8A%20final.md`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
}
