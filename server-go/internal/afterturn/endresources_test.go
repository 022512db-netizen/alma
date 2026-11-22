package afterturn

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func parseObj(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMergeEndResources(t *testing.T) {
	in := []*jsonx.Object{}
	for _, p := range []string{"/a", "/b"} {
		o := jsonx.NewObject()
		o.Set("type", "file")
		o.Set("path", p)
		in = append(in, o)
	}
	for cur, want := range map[string]string{
		`{}`: `[{"type":"file","path":"/a"},{"type":"file","path":"/b"}]`,
		`{"endResources":[{"type":"file","path":"/b","title":"x"},{"type":"link","target":"u"}]}`: `[{"type":"file","path":"/b","title":"x"},{"type":"link","target":"u"},{"type":"file","path":"/a"}]`,
		`{"endResources":null}`:   "",
		`{"endResources":"ab"}`:   "",
		`{"endResources":[null]}`: "",
		`"str"`:                   `[{"type":"file","path":"/a"},{"type":"file","path":"/b"}]`,
	} {
		got, ok := mergeEndResources(parseObj(t, cur), in)
		if want == "" {
			if ok {
				t.Errorf("%s: merged %s, want Node's", cur, jsonx.MarshalString(got))
			}
			continue
		}
		if !ok || jsonx.MarshalString(got) != want {
			t.Errorf("%s: %s %v", cur, jsonx.MarshalString(got), ok)
		}
	}
}

func TestPaths(t *testing.T) {
	for in, want := range map[string]string{
		"~":          "/h",
		"~/a/../b/":  "/h/b/",
		"~//x":       "/h/x",
		"~x":         "~x",
		"/plain/../": "/plain/../",
	} {
		if got := expandHome(in, "/h"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := resolvePath("/w/s/", "a/../b/"); got != "/w/s/b" {
		t.Fatal(got)
	}
	for in, want := range map[string]bool{"/x": true, "~": true, "~/": true, "C:\\x": true, "c:/": true, "x": false, "~x": false, "": false} {
		if probablyAbsolute(in) != want {
			t.Errorf("%q", in)
		}
	}
}

func TestCollectToolHints(t *testing.T) {
	long := strings.Repeat("a", 199) + "😀b"
	parts := parseObj(t, `[
		{"type":"tool-Write","state":"output-available","input":{"file_path":"/w"}},
		{"type":"tool-Edit","state":"done","input":{"file_path":"e"}},
		{"type":"tool-Edit","state":"input-available","input":{"file_path":"skip"}},
		{"type":"tool-Bash","state":"done","input":{"command":"`+strings.Repeat("c", 201)+`"}},
		{"type":"tool-Write","state":"done","input":"str"},
		{"type":"text","text":"x"}
	]`).([]any)
	hints, err := collectToolHints(parts)
	if err != nil || len(hints) != 3 || hints[0] != (toolHint{"write", "/w"}) || hints[1] != (toolHint{"edit", "e"}) ||
		hints[2].detail != strings.Repeat("c", 200)+"…" {
		t.Fatalf("%v %v", hints, err)
	}
	bash := jsonx.NewObject()
	bash.Set("type", "tool-Bash")
	bash.Set("state", "done")
	in := jsonx.NewObject()
	in.Set("command", long)
	bash.Set("input", in)
	if _, err := collectToolHints([]any{bash}); err != errNode {
		t.Fatal("a split pair must defer", err)
	}
}
