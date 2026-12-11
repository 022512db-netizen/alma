package turns

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G297: /ls lists in fs.readdir's order (byte order from libuv's scandir
// sort; the file system's own on Windows, NTFS comparing upper-cased).
func TestG297SlashLsOrder(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"a.txt", "B.txt", "_x"} {
		if err := os.WriteFile(filepath.Join(root, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := slashRun(&nativeWorkspace{root: root}, &nodebridge.TurnNativeSlash{DefaultRoot: root}, nil, jsjson.Obj("command", "/ls"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"- B.txt", "- _x", "- a.txt", "d c"}
	if nativeWindows {
		want = []string{"- a.txt", "- B.txt", "d c", "- _x"}
	}
	if got := jsjson.MarshalString(out); !strings.Contains(got, `"output":"`+strings.Join(want, `\n`)+`"`) {
		t.Fatalf("ls %s, want %q", got, want)
	}
}
