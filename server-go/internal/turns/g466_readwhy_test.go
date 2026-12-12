package turns

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func TestG466ReadWhy(t *testing.T) {
	root := t.TempDir()
	// Node: Buffer.from([0x61,0xe2,0x82,0x41,0xff,0x0a,0xb5,0xc4,0xc3]).toString('utf8')
	if err := os.WriteFile(filepath.Join(root, "gbk.txt"), []byte{0x61, 0xe2, 0x82, 0x41, 0xff, 0x0a, 0xb5, 0xc4, 0xc3}, 0o644); err != nil {
		t.Fatal(err)
	}
	w := &nativeWorkspace{root: root}
	out, err := w.read(jsjson.Obj("file_path", "gbk.txt"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.(*jsjson.Object).GetString("content"); got != "a�A�\n���" {
		t.Fatalf("%q", got)
	}
	hw := &nativeWorkspace{root: root, hashline: true}
	if _, err := hw.read(jsjson.Obj("file_path", "gbk.txt"), nil); err != nil {
		t.Fatal(err)
	}

	for in, want := range map[*jsjson.Object]string{
		jsjson.Obj("file_path", "gbk.txt", "offset", "x"): "read offset not an integer",
		jsjson.Obj("file_path", "gbk.txt", "limit", 0.0):  "read limit not a positive integer",
	} {
		if _, err := w.read(in, nil); nodeWhyOf(err) != want {
			t.Errorf("%v: %v, want %q", in, err, want)
		}
	}
	for in, want := range map[*jsjson.Object]string{
		jsjson.Obj("file_path", 1.0):          "read path not a string",
		jsjson.Obj("file_path", "ſecret.txt"): "read path folds",
		jsjson.Obj("file_path", "a.txt"):      "",
	} {
		if got := readNodeWhy(in); got != want || readNeedsNode(in) != (want != "") {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
	t.Setenv("ALMA_NODE_READ_IMAGE", "1")
	if got := readNodeWhy(jsjson.Obj("file_path", "a.png")); got != "read image not Go's" {
		t.Errorf("%q", got)
	}
}
