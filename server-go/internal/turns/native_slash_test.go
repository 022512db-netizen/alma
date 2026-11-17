package turns

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestSlashRun(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "b.txt"), []byte(strings.Repeat("é", 1500)), 0o644)
	os.WriteFile(filepath.Join(root, "sub dir", "a.txt"), []byte("hi"), 0o644)
	os.WriteFile(filepath.Join(root, "emoji.txt"), []byte(strings.Repeat("a", 1999)+"😀"), 0o644)
	os.Symlink(filepath.Join(root, "sub dir"), filepath.Join(root, "link"))
	nw := &nativeWorkspace{root: root}
	sc := &nodebridge.TurnNativeSlash{DefaultRoot: filepath.Dir(root)}
	run := func(cmd string) string {
		t.Helper()
		out, err := slashRun(nw, sc, jsjson.Obj("command", cmd))
		var te *nativeToolError
		switch {
		case errors.As(err, &te):
			return "THROW " + te.Msg
		case err != nil:
			return "ERR " + err.Error()
		}
		return jsjson.MarshalString(out)
	}
	for _, c := range []struct{ cmd, want string }{
		{" /pwd ", `{"command":" /pwd ","success":true,"output":".."}`},
		{"/ls", `{"command":"/ls","success":true,"output":"- b.txt\n- emoji.txt\n- link\nd sub dir"}`},
		{`/ls "sub dir"`, `{"command":"/ls \"sub dir\"","success":true,"output":"- a.txt"}`},
		{`/cat sub" "dir/a.txt`, `{"command":"/cat sub\" \"dir/a.txt","success":true,"output":"hi"}`},
		{"/cat", `{"command":"/cat","success":false,"output":"Usage: /cat <path>"}`},
		{"/nope x", `{"command":"/nope x","success":false,"output":"Unknown slash command: /nope"}`},
		{"pwd", "THROW Slash commands must start with /."},
		{"/  ", "THROW Missing slash command name."},
		{"/todo", "ERR " + errNativeFallback.Error()},
		{"/constructor", "ERR " + errNativeFallback.Error()},
		{"/ls missing", "ERR " + errNativeFallback.Error()},
		{"/cat emoji.txt", "ERR " + errNativeFallback.Error()},
	} {
		if got := run(c.cmd); got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.cmd, got, c.want)
		}
	}
	if got := run("/cat b.txt"); !strings.Contains(got, `"success":true`) || strings.Count(got, "é") != 1500 {
		t.Errorf("cat counts UTF-16 units: %d", strings.Count(got, "é"))
	}
	sc.DefaultRoot = root
	if got := run("/pwd"); got != `{"command":"/pwd","success":true,"output":"."}` {
		t.Errorf("pwd at the root: %s", got)
	}
}
