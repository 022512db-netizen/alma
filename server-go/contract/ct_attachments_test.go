//go:build contract

package contract

import (
	"bytes"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var mcUploadNameRE = regexp.MustCompile(`^upload-[0-9a-f]{16}\.(png|jpg|webp|gif|bin)$`)

// mcCachePath turns a gallery-cache URL into the path on this server.
func mcCachePath(t *testing.T, u string) string {
	t.Helper()
	p, err := url.Parse(u)
	if err != nil || !strings.HasPrefix(p.Path, "/api/gallery/cache/") {
		t.Fatalf("not a gallery cache url: %q", u)
	}
	return p.Path
}

func TestAttachmentsImageUpload(t *testing.T) {
	c := newClient(t)
	// route: POST /api/attachments/image
	up := mcRaw(t, "POST", "/api/attachments/image", "image/png", mcPNG, nil).Want(200).Obj()
	assertShape(t, "image upload", up, obj{
		"url": "string", "filename": "string", "mediaType": "image/png",
		"width": float64(1), "height": float64(1), "filePath": "string",
	})
	name := str(up["filename"])
	if !mcUploadNameRE.MatchString(name) || !strings.HasSuffix(name, ".png") {
		t.Fatalf("upload filename %q", name)
	}
	if !strings.HasPrefix(str(up["url"]), "http://localhost:") || !strings.HasSuffix(str(up["url"]), "/api/gallery/cache/"+name) {
		t.Fatalf("upload url %q", up["url"])
	}
	if filepath.Base(str(up["filePath"])) != name || !filepath.IsAbs(str(up["filePath"])) {
		t.Fatalf("upload filePath %q", up["filePath"])
	}
	// Same bytes → same file (content hash).
	again := mcRaw(t, "POST", "/api/attachments/image", "image/png; charset=binary", mcPNG, nil).Want(200).Obj()
	if again["filename"] != name || again["url"] != up["url"] {
		t.Fatalf("re-upload %v, first %v", again, up)
	}

	// route: USE /api/gallery/cache
	served := c.get(mcCachePath(t, str(up["url"]))).Want(200)
	if !bytes.Equal(served.Body, mcPNG) || !strings.HasPrefix(served.Header.Get("Content-Type"), "image/png") {
		t.Fatalf("gallery cache served %d bytes, type %q", len(served.Body), served.Header.Get("Content-Type"))
	}
	if served.Header.Get("ETag") == "" || !strings.Contains(served.Header.Get("Cache-Control"), "max-age=86400") {
		t.Fatalf("gallery cache headers %v", served.Header)
	}
	c.get("/api/gallery/cache/" + mcToken("missing") + ".png").Want(404)

	// octet-stream is taken as JPEG; an unknown image type keeps its media
	// type but gets .bin; a non-image body has no dimensions.
	oct := mcRaw(t, "POST", "/api/attachments/image", "application/octet-stream", mcPNG, nil).Want(200).Obj()
	assertShape(t, "octet-stream upload", oct, obj{"mediaType": "image/jpeg", "width": float64(1)})
	if !strings.HasSuffix(str(oct["filename"]), ".jpg") {
		t.Fatalf("octet-stream filename %v", oct["filename"])
	}
	bmp := mcRaw(t, "POST", "/api/attachments/image", "image/bmp", []byte("ct-not-really-an-image"), nil).Want(200).Obj()
	assertShape(t, "bmp upload", bmp, obj{"mediaType": "image/bmp"})
	if !strings.HasSuffix(str(bmp["filename"]), ".bin") {
		t.Fatalf("image/bmp filename %v", bmp["filename"])
	}
	if _, ok := bmp["width"]; ok {
		t.Fatalf("undecodable image has width: %v", bmp)
	}

	// No bytes: empty body, a JSON body, or a type express.raw ignores.
	for _, tc := range []struct {
		ctype string
		body  []byte
	}{
		{"image/png", nil},
		{"application/json", []byte(`{"a":1}`)},
		{"text/plain", []byte("hello")},
		{"", mcPNG},
	} {
		r := mcRaw(t, "POST", "/api/attachments/image", tc.ctype, tc.body, nil).Want(400).Obj()
		assertShape(t, "image upload without bytes ("+tc.ctype+")", r, obj{"error": "No image bytes in request body"})
	}
}

func TestAttachmentsFileUpload(t *testing.T) {
	// route: POST /api/attachments/file
	body := []byte("ct pptx-ish bytes")
	up := mcRaw(t, "POST", "/api/attachments/file", "application/vnd.openxmlformats-officedocument.presentationml.presentation", body,
		map[string]string{"X-Alma-Filename": url.PathEscape("../My Deck.PPTX")}).Want(200).Obj()
	assertShape(t, "file upload", up, obj{"filePath": "string", "filename": "string", "size": float64(len(body))})
	if !regexp.MustCompile(`^attachment-[0-9a-f]{16}\.pptx$`).MatchString(str(up["filename"])) || filepath.Base(str(up["filePath"])) != up["filename"] {
		t.Fatalf("file upload %v", up)
	}
	// No name → .bin; any content type is taken raw except JSON/urlencoded,
	// which the global parsers consume first.
	plain := mcRaw(t, "POST", "/api/attachments/file", "text/plain", []byte("ct plain"), nil).Want(200).Obj()
	if !strings.HasSuffix(str(plain["filename"]), ".bin") || plain["size"] != float64(8) {
		t.Fatalf("unnamed upload %v", plain)
	}
	odd := mcRaw(t, "POST", "/api/attachments/file", "text/plain", []byte("ct odd"), map[string]string{"X-Alma-Filename": "%E0%A4%A"}).Want(200).Obj()
	if !strings.HasPrefix(str(odd["filename"]), "attachment-") {
		t.Fatalf("undecodable name upload %v", odd)
	}
	for _, ctype := range []string{"text/plain", "application/json"} {
		var b []byte
		if ctype == "application/json" {
			b = []byte(`{"x":1}`)
		}
		r := mcRaw(t, "POST", "/api/attachments/file", ctype, b, nil).Want(400).Obj()
		assertShape(t, "file upload without bytes", r, obj{"error": "No file bytes in request body"})
	}
}

func TestAttachmentsResolvePath(t *testing.T) {
	c := newClient(t)
	up := mcRaw(t, "POST", "/api/attachments/image", "image/png", mcPNG, nil).Want(200).Obj()
	name := str(up["filename"])

	// route: GET /api/attachments/resolve-path
	assertShape(t, "resolve without url", c.get("/api/attachments/resolve-path").Want(400).Obj(), obj{"error": "url is required"})
	assertShape(t, "resolve foreign url", c.get("/api/attachments/resolve-path?url="+url.QueryEscape("https://example.invalid/x.png")).Want(404).Obj(),
		obj{"error": "not a resolvable attachment url"})
	assertShape(t, "resolve missing file", c.get("/api/attachments/resolve-path?url="+url.QueryEscape("http://localhost/api/gallery/cache/"+mcToken("gone")+".png")).Want(404).Obj(),
		obj{"error": "not found"})
	for _, u := range []string{
		str(up["url"]),
		"http://elsewhere:1/api/gallery/cache/" + name + "?v=1#frag",
		"/api/gallery/cache/..%2F..%2F" + name, // traversal is reduced to the basename
	} {
		got := c.get("/api/attachments/resolve-path?url=" + url.QueryEscape(u)).Want(200).Obj()
		assertShape(t, "resolve "+u, got, obj{"path": up["filePath"]})
	}
}
