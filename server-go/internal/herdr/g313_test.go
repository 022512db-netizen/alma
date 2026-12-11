package herdr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// G313: an upload that fails on disk is Node's 500 with the fs error's
// message, not a 404.
func TestG313UploadFails(t *testing.T) {
	reg, s := setup(t)
	// uploads is a file: every folder under it fails.
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir(), "uploads"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	up := filepath.Join(s.dir(), "uploads")
	for _, c := range []struct{ target, body string }{
		// Node's mkdirp: uploads itself is the file, EEXIST.
		{"/api/herdr/upload", "EEXIST: file already exists, mkdir '" + up + "'"},
		// A folder under it: ENOTDIR, naming the folder asked for.
		{"/api/herdr/upload?name=a.pdf", "ENOTDIR: not a directory, mkdir '" + up + string(filepath.Separator)},
		{"/api/herdr/upload?upload=abcd-1234&name=v.mov&offset=0", "ENOTDIR: not a directory, mkdir '" + filepath.Join(up, ".partial") + "'"},
	} {
		target := c.target
		w := want(t, reg, "POST", target, "image/png", "PNG", 500)
		if body := w.Body.String(); !strings.HasPrefix(body, c.body) {
			t.Errorf("%s: %q", target, body)
		}
		if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("%s: %s", target, ct)
		}
	}
}
