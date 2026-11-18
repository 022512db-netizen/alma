package turns

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestHashlineFixture replays testdata/hashline_cases.json, which
// electron/tools/hashline.go.test.ts builds from hashline.ts, readTextPage.ts
// and hashlineEditTool: the line hashes, hashline Reads and Edits give Node's
// exact output and file, and every case where Node throws goes to Node.
func TestHashlineFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/hashline_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Hashes []struct {
			Idx  int    `json:"idx"`
			Line string `json:"line"`
			Hash string `json:"hash"`
		} `json:"hashes"`
		Reads []struct {
			Text    string `json:"text"`
			Offset  int    `json:"offset"`
			Limit   int    `json:"limit"`
			Content string `json:"content"`
		} `json:"reads"`
		Edits []struct {
			Name   string          `json:"name"`
			File   string          `json:"file"`
			Input  json.RawMessage `json:"input"`
			Output json.RawMessage `json:"output"`
			Error  *string         `json:"error"`
			After  string          `json:"after"`
		} `json:"edits"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Hashes) == 0 || len(fx.Reads) == 0 || len(fx.Edits) == 0 {
		t.Fatal("empty fixture")
	}
	for _, h := range fx.Hashes {
		got, ok := hashLine(h.Idx, h.Line)
		if !ok || got != h.Hash {
			t.Errorf("hash(%d, %q) = %q %v, want %q", h.Idx, h.Line, got, ok, h.Hash)
		}
	}
	for i, r := range fx.Reads {
		got, ok := readTextPageFmt(r.Text, r.Offset, r.Limit, hashLineTag)
		if !ok || got != r.Content {
			t.Errorf("read #%d: ok=%v\n got %.300q\nwant %.300q", i, ok, got, r.Content)
		}
	}
	for _, c := range fx.Edits {
		root := t.TempDir()
		v, err := jsjson.Decode(c.Input)
		if err != nil {
			t.Fatal(err)
		}
		in, ok := nativeValidate("EditHashline", v)
		if !ok {
			t.Errorf("%s: Go's schema rejects %s", c.Name, c.Input)
			continue
		}
		w := &nativeWorkspace{root: root, hashline: true}
		p, err := w.resolve(in.GetString("path"))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c.File), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := w.editHashline(in, p)
		after, _ := os.ReadFile(p)
		if c.Error != nil {
			if !errors.Is(err, errNativeFallback) {
				t.Errorf("%s: Node throws %q; Go gives %v %v", c.Name, *c.Error, out, err)
			}
			if string(after) != c.File {
				t.Errorf("%s: Go changed the file before handing it to Node: %q", c.Name, after)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		got := jsjson.MarshalString(out)
		want, _ := jsjson.Normalize(c.Output)
		// Recorded on POSIX: Node on Windows names the file with
		// backslashes ("subdir path"), as Go does.
		want = []byte(osPaths(string(want), "sub/dir/f.txt"))
		if got != string(want) {
			t.Errorf("%s:\n got %s\nwant %s", c.Name, got, want)
		}
		if string(after) != c.After {
			t.Errorf("%s file:\n got %q\nwant %q", c.Name, after, c.After)
		}
	}
}

// TestHashlineHandsBackUnknownCodePoints: a code point Go's Unicode tables do
// not know may be a letter to JS's \p{L}: Node hashes that line.
func TestHashlineHandsBackUnknownCodePoints(t *testing.T) {
	if _, ok := hashLine(1, "abc"); !ok {
		t.Fatal("ASCII line")
	}
	if _, ok := hashLine(1, "x \U000E0080 y"); ok { // unassigned
		t.Error("an unassigned code point is hashed in Go")
	}
	if _, ok := readTextPageFmt("a\n\U000E0080", 1, 2000, hashLineTag); ok {
		t.Error("Read formats a line Go cannot hash")
	}
}
