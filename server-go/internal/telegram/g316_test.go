package telegram

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G316: the people folder in readdirSync's order, which on Windows is the
// file system's (NTFS: case-insensitive), elsewhere strcmp's.
func TestG316DetectUsersOrder(t *testing.T) {
	dir := t.TempDir()
	people := filepath.Join(dir, "people")
	if err := os.MkdirAll(people, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"B.md": "telegram_id: 2\nname: Bea\n", "a.md": "telegram_id: 1\nname: Al\n"} {
		if err := os.WriteFile(filepath.Join(people, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := detectUsers(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"2","firstName":"Bea"},{"id":"1","firstName":"Al"}]`
	if runtime.GOOS == "windows" {
		want = `[{"id":"1","firstName":"Al"},{"id":"2","firstName":"Bea"}]`
	}
	if s := string(jsonx.Marshal(got)); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
}
