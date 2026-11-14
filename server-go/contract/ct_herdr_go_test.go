//go:build contract

package contract

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The herdr file routes the Go server serves (internal/herdr): the stored
// transcript images, agent screenshots by path, and the edges of the
// upload's name and type handling. Files are written only under the
// server's sandbox HOME.

func herdrGet(t *testing.T, path string, hdr ...string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, ctBase+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, b.String(), resp.Header
}

func TestCtHerdrImage(t *testing.T) {
	c := newClient(t)
	home := ctSandboxHome(t, c)
	dir := filepath.Join(home, "data", "herdr", "images")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := strings.ReplaceAll(uniq("ab"), "-", "")
	name = (name + strings.Repeat("0", 32))[:32]
	name = regexp.MustCompile(`[^0-9a-f]`).ReplaceAllString(name, "0") + ".png"
	data := "\x89PNG-contract-image"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	// route: GET /api/herdr/image/:name
	st, body, h := herdrGet(t, "/api/herdr/image/"+name)
	if st != 200 || body != data {
		t.Fatalf("image: %d %q", st, body)
	}
	if h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "private, max-age=31536000, immutable" ||
		h.Get("Accept-Ranges") != "bytes" || h.Get("Content-Length") != strconv.Itoa(len(data)) || h.Get("Last-Modified") == "" {
		t.Fatalf("image headers: %v", h)
	}
	etag := h.Get("ETag")
	if !regexp.MustCompile(`^W/"` + strconv.FormatInt(int64(len(data)), 16) + `-[0-9a-f]+"$`).MatchString(etag) {
		t.Fatalf("image etag %q", etag)
	}
	// A cached copy is still good.
	if st, body, h2 := herdrGet(t, "/api/herdr/image/"+name, "If-None-Match", etag); st != 304 || body != "" {
		t.Fatalf("image revalidation: %d %q (sent %s, got %v)", st, body, etag, h2)
	}
	if st, body, _ := herdrGet(t, "/api/herdr/image/"+name, "Range", "bytes=1-3"); st != 206 || body != data[1:4] {
		t.Fatalf("image range: %d %q", st, body)
	}
	for _, n := range []string{strings.TrimSuffix(name, ".png") + ".jpg", "x.png", strings.ToUpper(name)} {
		if st, body, _ := herdrGet(t, "/api/herdr/image/"+n); st != 404 || body != "" {
			t.Fatalf("image %s: %d %q", n, st, body)
		}
	}
}

func TestCtHerdrFileEdges(t *testing.T) {
	c := newClient(t)
	home := ctSandboxHome(t, c)
	dir := filepath.Join(home, uniq("shots"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	img := "GIF89a-contract"
	if err := os.WriteFile(filepath.Join(dir, "Shot.GIF"), []byte(img), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "Shot.GIF"), filepath.Join(dir, "link.jpeg")); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "folder.png"), 0o755)
	os.WriteFile(filepath.Join(dir, ".hidden"), []byte("x"), 0o644)
	rel := strings.TrimPrefix(dir, home+"/")

	// route: GET /api/herdr/file
	for _, p := range []string{"~/" + rel + "/Shot.GIF", dir + "/./x/../Shot.GIF", "~/" + rel + "/link.jpeg"} {
		st, body, h := herdrGet(t, "/api/herdr/file?path="+url.QueryEscape(p))
		want := "image/gif"
		if strings.HasSuffix(p, ".jpeg") {
			want = "image/jpeg" // the asked-for name's type, not the target's
		}
		if st != 200 || body != img || h.Get("Content-Type") != want || h.Get("Cache-Control") != "private, max-age=60" || h.Get("ETag") != "" {
			t.Fatalf("file %s: %d %q %v", p, st, body, h)
		}
	}
	for p, want := range map[string]int{
		"~/" + rel + "/folder.png":  404,
		"~/" + rel + "/.hidden":     403,
		"~/" + rel + "/missing.png": 404,
		"~":                         400,
		"":                          400,
	} {
		if st, _, _ := herdrGet(t, "/api/herdr/file?path="+url.QueryEscape(p)); st != want {
			t.Fatalf("file %q: %d, want %d", p, st, want)
		}
	}
	st, body, _ := herdrGet(t, "/api/herdr/file?path="+url.QueryEscape(dir+"/Shot.GIF")+"&path=x")
	// Express joins a repeated key with ",": the extension becomes ".GIF,x".
	if st != 403 || body != "only images are served" {
		t.Fatalf("file with two paths: %d %q", st, body)
	}
}

func TestCtHerdrUploadEdges(t *testing.T) {
	// The type comes from the Content-Type's media type, case and all.
	st, body, _ := herdrRaw(t, "POST", "/api/herdr/upload", "image/jpeg; charset=binary", []byte("jpg"))
	if st != 200 || !strings.HasSuffix(str(dig(herdrJSON(t, body), "path")), ".jpg") {
		t.Fatalf("jpeg with parameters: %d %s", st, body)
	}
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload", "IMAGE/PNG", []byte("png"))
	if st != 415 || body != "unsupported image type" {
		t.Fatalf("upper-case type: %d %q", st, body)
	}
	// A name that sanitizes to nothing counts as no name; leading dots go
	// before the spaces are trimmed.
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?name=...", "text/plain", []byte("x"))
	if st != 415 {
		t.Fatalf("an empty name: %d %q", st, body)
	}
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?name="+url.QueryEscape(" ... "), "text/plain", []byte("x"))
	if st != 200 || filepath.Base(str(dig(herdrJSON(t, body), "path"))) != "..." {
		t.Fatalf("a name of dots after a space: %d %q", st, body)
	}
	// A long name keeps its first 120 characters.
	long := strings.Repeat("é", 130) + ".txt"
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?name="+url.QueryEscape(long), "text/plain", []byte("x"))
	if st != 200 || filepath.Base(str(dig(herdrJSON(t, body), "path"))) != strings.Repeat("é", 120) {
		t.Fatalf("a long name: %d %s", st, body)
	}
	// A JSON body is stored as bytes, not parsed.
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?name=data.json", "application/json", []byte(`{"a": 1}`))
	if st != 200 {
		t.Fatalf("json upload: %d %s", st, body)
	}
	p := str(dig(herdrJSON(t, body), "path"))
	if b, err := os.ReadFile(p); err == nil && string(b) != `{"a": 1}` {
		t.Fatalf("json upload stored %q", b)
	}
	// Parts: offset "" is 0 and "0x1" is 1, as Number() reads them.
	id := strings.ReplaceAll(uniq("ctedge"), "_", "-")
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?upload="+id+"&offset=&name=p.bin", "", []byte("a"))
	if st != 200 || body != `{"received":1}` {
		t.Fatalf("part at offset '': %d %q", st, body)
	}
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?upload="+id+"&offset=0x1&name=p.bin&done=1", "", []byte("b"))
	if st != 200 || !strings.HasSuffix(str(dig(herdrJSON(t, body), "path")), "/p.bin") {
		t.Fatalf("part at offset 0x1: %d %q", st, body)
	}
	st, body, _ = herdrRaw(t, "POST", "/api/herdr/upload?upload="+id+"&offset=1.5&name=p.bin", "", []byte("c"))
	if st != 400 || body != `{"error":"bad offset"}` {
		t.Fatalf("fractional offset: %d %q", st, body)
	}
}
