package turns

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// G443: Grep answers a missing path and rg's own errors as grep.ts throws
// them, and says why where it still hands a call to Node.
func TestG443GrepErrors(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\n"), 0o644)
	w := &nativeWorkspace{root: root}
	ctx := context.Background()

	_, err := w.grep(ctx, jsjson.Obj("pattern", "x", "path", "nope"))
	if err == nil || err.Error() != `Path "nope" does not exist.` || nodeWhyOf(err) != "" {
		t.Errorf("missing path: %v", err)
	}
	for _, c := range []struct {
		in  *jsjson.Object
		why string
	}{
		{jsjson.Obj("pattern", ""), "grep: pattern"},
		{jsjson.Obj("pattern", "x", "path", float64(1)), "grep: path not a string"},
		{jsjson.Obj("pattern", "x", "output_mode", "lines"), "grep: output mode"},
		{jsjson.Obj("pattern", "x", "glob", float64(1)), "grep: glob not a string"},
	} {
		if _, err := w.grep(ctx, c.in); nodeWhyOf(err) != c.why {
			t.Errorf("%s: %v, want %q", jsjson.MarshalString(c.in), err, c.why)
		}
	}

	if _, err := exec.LookPath("rg"); err != nil {
		t.Log("rg not installed: rg errors not checked")
		return
	}
	_, err = w.grep(ctx, jsjson.Obj("pattern", "(", "path", "."))
	if err == nil || nodeWhyOf(err) != "" || !strings.Contains(err.Error(), "regex parse error") {
		t.Errorf("bad pattern: %v", err)
	}
}
