package turns

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestNativeValidate: Go's copies of the native tools' schemas give zod's
// output (keys, order, defaults, coercion) or send the input to Node.
// electron/tools/nativeValidate.test.ts checks the same file against the
// real schemas.
func TestNativeValidate(t *testing.T) {
	raw, err := os.ReadFile("testdata/native_validate.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Keys  map[string][]string `json:"keys"`
		Cases []struct {
			Tool   string          `json:"tool"`
			Input  json.RawMessage `json:"input"`
			Output json.RawMessage `json:"output"`
			// Go "node": zod accepts it, Go leaves it to Node.
			Go string `json:"go"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Keys) != len(nativeSchemas)+len(nativePassThrough) {
		t.Errorf("tools: fixture %d, Go %d", len(fx.Keys), len(nativeSchemas)+len(nativePassThrough))
	}
	for tool, keys := range fx.Keys {
		if nativePassThrough[tool] {
			if len(keys) != 0 {
				t.Errorf("%s: a pass-through schema with keys %v", tool, keys)
			}
			continue
		}
		var got []string
		for _, f := range nativeSchemas[tool] {
			got = append(got, f.name)
		}
		if !reflect.DeepEqual(got, keys) {
			t.Errorf("%s keys: Go %v, schema %v", tool, got, keys)
		}
	}
	for i, c := range fx.Cases {
		in, err := jsjson.Decode(c.Input)
		if err != nil {
			t.Fatal(err)
		}
		out, ok := nativeValidate(c.Tool, in)
		if c.Go == "node" {
			if ok {
				t.Errorf("#%d %s %s: Go accepted it (%v); it is Node's", i, c.Tool, c.Input, out)
			}
			continue
		}
		if string(c.Output) == "null" {
			if ok {
				t.Errorf("#%d %s %s: Go accepted it (%v); zod rejects it", i, c.Tool, c.Input, out)
			}
			continue
		}
		if !ok {
			t.Errorf("#%d %s %s: Go sends it to Node; zod accepts it", i, c.Tool, c.Input)
			continue
		}
		got, _ := jsjson.Marshal(out)
		var want any
		wantObj, _ := jsjson.Decode(c.Output)
		want = wantObj
		wb, _ := jsjson.Marshal(want)
		if string(got) != string(wb) {
			t.Errorf("#%d %s %s:\n got %s\nwant %s", i, c.Tool, c.Input, got, wb)
		}
	}
	if _, ok := nativeValidate("Bash", jsjson.Obj("command", "ls")); ok {
		t.Error("Bash is not a native schema")
	}
	if _, ok := nativeValidate("Read", "a.txt"); ok {
		t.Error("a non-object input goes to Node")
	}
}
