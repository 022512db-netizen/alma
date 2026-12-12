package turns

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestNativeIssues: for inputs zod refuses, Go writes zod's error text
// (JSON.stringify(issues, null, 2)) or leaves it to Node ("go":"node").
// electron/tools/nativeValidate.test.ts checks the issues against zod.
func TestNativeIssues(t *testing.T) {
	raw, err := os.ReadFile("testdata/native_issues.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Cases []struct {
			Tool   string          `json:"tool"`
			Input  json.RawMessage `json:"input"`
			Issues json.RawMessage `json:"issues"`
			Go     string          `json:"go"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) < 1000 {
		t.Fatalf("only %d cases", len(fx.Cases))
	}
	bad := 0
	for i, c := range fx.Cases {
		in, err := jsjson.Decode(c.Input)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if _, ok := nativeValidate(c.Tool, in); ok {
			t.Errorf("case %d %s %s: Go accepts what zod refuses", i, c.Tool, c.Input)
			continue
		}
		issues, err := jsjson.Decode(c.Issues)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		m, _ := jsjson.Marshal(issues)
		var want bytes.Buffer
		if err := json.Indent(&want, m, "", "  "); err != nil {
			t.Fatal(err)
		}
		got, ok := nativeIssues(c.Tool, in)
		switch {
		case c.Go == "node":
			if ok {
				t.Errorf("case %d %s %s: marked for Node, Go wrote it", i, c.Tool, c.Input)
				bad++
			}
		case !ok:
			t.Errorf("case %d %s %s: Go left it to Node", i, c.Tool, c.Input)
			bad++
		case got != want.String():
			t.Errorf("case %d %s %s:\n got %s\nwant %s", i, c.Tool, c.Input, compact(got), m)
			bad++
		}
		if bad > 40 {
			t.Fatal("too many")
		}
	}
}

func compact(s string) string {
	var b bytes.Buffer
	if json.Compact(&b, []byte(s)) != nil {
		return s
	}
	return b.String()
}

// TestNativeIssuesUnsure: values Go can't word as zod does go to Node.
func TestNativeIssuesUnsure(t *testing.T) {
	for _, c := range []struct {
		tool string
		in   any
	}{
		{"WebFetch", jsjson.Obj("url", "ht tp://x")},
		{"Task", jsjson.Obj("description", "abc", "prompt", "p", "max_steps", "\u00a0x")},
		{"Task", jsjson.Obj("description", "abc", "prompt", "p", "subagent_type", "coder", "handoff", jsjson.Obj("goal", jsjson.Obj("length", 0.0)))},
		{"Bash", jsjson.Obj("command", jsjson.Obj("length", 0.0), "description", "d")},
	} {
		if s, ok := nativeIssues(c.tool, c.in); ok {
			t.Errorf("%s %v: Go wrote %s", c.tool, c.in, s)
		}
	}
	if _, ok := nativeIssues("Read", jsjson.Obj("file_path", "a")); ok {
		t.Error("valid input: an issue")
	}
}
