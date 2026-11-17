package turns

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/jsonx"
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
	var todos func() []any
	run := func(cmd string) string {
		t.Helper()
		out, err := slashRun(nw, sc, todos, jsjson.Obj("command", cmd))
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
	// /todo reads the Go server's store: String() of status and content.
	var list []any
	todos = func() []any { return list }
	if got := run("/todo"); got != `{"command":"/todo","success":true,"output":"Todo list is empty."}` {
		t.Errorf("empty todo: %s", got)
	}
	v, err := jsonx.Parse([]byte(`[{"content":"a","status":"pending"},{"content":1.5,"status":null},{"content":{"x":1},"status":[null,"b",2]},{}]`))
	if err != nil {
		t.Fatal(err)
	}
	list = v.([]any)
	want := `{"command":"/todo","success":true,"output":"- [pending] a\n- [null] 1.5\n- [,b,2] [object Object]\n- [undefined] undefined"}`
	if got := run("/todo"); got != want {
		t.Errorf("todo:\n got %s\nwant %s", got, want)
	}
	list = []any{"s"}
	if got := run("/todo"); got != "ERR "+errNativeFallback.Error() {
		t.Errorf("a non-object todo: %s", got)
	}
	todos = nil
	sc.DefaultRoot = root
	if got := run("/pwd"); got != `{"command":"/pwd","success":true,"output":"."}` {
		t.Errorf("pwd at the root: %s", got)
	}
}
