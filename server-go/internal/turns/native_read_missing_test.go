package turns

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// read.ts's assertFileExists: a missing path (an image's too, since the
// check comes before the extension routing) and a directory are the tool's
// own errors, answered in Go rather than handed to Node.
func TestNativeReadMissingAndDirectory(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "dir"), 0o755)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("hi\n"), 0o644)
	w := &nativeWorkspace{root: root}
	for _, c := range []struct{ path, want string }{
		{"missing.txt", "File does not exist."},
		{"missing.png", "File does not exist."},
		{"nodir/missing.txt", "File does not exist."},
		{"dir", "Target path is not a file."},
	} {
		_, err := w.read(jsjson.Obj("file_path", c.path), nil)
		var te *nativeToolError
		if !errors.As(err, &te) || te.Msg != c.want {
			t.Errorf("read(%q) = %v, want tool error %q", c.path, err, c.want)
		}
	}
	if _, err := w.read(jsjson.Obj("file_path", "a.txt"), nil); err != nil {
		t.Errorf("read(a.txt) = %v", err)
	}
}
