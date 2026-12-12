package server

import (
	"os"
	"path/filepath"
	"testing"
)

// G456: a tasks.json with a lone surrogate is read in Go when each record's
// text is JSON.stringify's: the escapes kept, the list text without its
// messages; anything Go cannot be sure of stays Node's.
func TestG456LoneTasks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tasks.json")
	old := idleTaskFile
	idleTaskFile = func() (string, error) { return p, nil }
	t.Cleanup(func() { idleTaskFile = old })
	t.Setenv("ALMA_NODE_LONE_TASKS", "")
	t.Setenv("ALMA_NODE_GEN_LAZY_AGENTS", "")

	type want struct{ why, text, list string }
	for in, w := range map[string]want{
		// as persistTasks writes it: JSON.stringify(recent, null, 2)
		"[\n  {\n    \"id\": \"a\",\n    \"status\": \"completed\",\n    \"output\": \"x\\ud83d\",\n    \"messages\": [\n      {\n        \"role\": \"user\",\n        \"content\": \"\\udc00 \\\"messages\\\": 1\"\n      }\n    ],\n    \"n\": {\"messages\": 2}\n  }\n]": {
			"", `{"id":"a","status":"completed","output":"x\ud83d","messages":[{"role":"user","content":"\udc00 \"messages\": 1"}],"n":{"messages":2}}`,
			`{"id":"a","status":"completed","output":"x\ud83d","n":{"messages":2}}`,
		},
		// a later record with the same id takes the first one's place
		`[{"id":"a","t":"\ud800"},{"id":"b","status":"failed"},{"id":"a","t":"\udfff","v":2}]`: {"", `{"id":"a","t":"\udfff","v":2}|{"id":"b","status":"failed"}`, ""},
		`[{"id":"a","\ud800":1}]`: {"", `{"id":"a","\ud800":1}`, `{"id":"a","\ud800":1}`},
		// not JSON.stringify's: an uppercase escape, an escaped pair, a
		// duplicate key, keys out of JS's order
		`[{"id":"a","t":"\uD800"}]`:             {"tasks file lone surrogate", "", ""},
		`[{"id":"a","t":"\ud83d\ude00\ud800"}]`: {"tasks file lone surrogate", "", ""},
		`[{"id":"a","t":"\ud800","t":1}]`:       {"tasks file lone surrogate", "", ""},
		`[{"id":"a","b":1,"1":2,"t":"\ud800"}]`: {"tasks file lone surrogate", "", ""},
		// G445: in an id, a parent or resumeFrom
		`[{"id":"a\ud800"}]`: {"tasks file lone surrogate", "", ""},
		// a cut-off task still goes to Node
		`[{"id":"a","status":"running","t":"\ud800"}]`: {"a cut-off task", "", ""},
		`[{"id":"a","t":"\ud800"},7]`:                  {"task record not an object", "", ""},
	} {
		if err := os.WriteFile(p, []byte(in), 0o644); err != nil {
			t.Fatal(err)
		}
		recs, why := loadIdleTasksWhy()
		text, list := "", ""
		for i, r := range recs {
			if i > 0 {
				text += "|"
				list += "|"
			}
			text += r.text
			list += r.listText
		}
		if why != w.why || text != w.text || (w.list != "" && list != w.list) {
			t.Errorf("%s:\n why %q\n text %s\n list %s", in, why, text, list)
		}
	}

	// the background count reads the records too
	os.WriteFile(p, []byte(`[{"id":"a","status":"completed","parentThreadId":"th","runInBackground":true,"t":"\ud800"}]`), 0o644)
	if n, why := idleBackgroundTasksWhy("th"); n != 0 || why != "" {
		t.Errorf("background: %d %q", n, why)
	}

	t.Setenv("ALMA_NODE_LONE_TASKS", "1")
	if _, why := loadIdleTasksWhy(); why != "tasks file lone surrogate" {
		t.Errorf("switch: %q", why)
	}
}

// G456: objectMembers splits at the top level only.
func TestG456ObjectMembers(t *testing.T) {
	for in, want := range map[string]int{
		`{}`: 0, `{"a":1}`: 1, `{"a":[1,2],"b":{"c":1,"d":2},"e":"x,\"y\",}"}`: 3,
	} {
		if m, ok := objectMembers(in); !ok || len(m) != want {
			t.Errorf("%s: %q %v", in, m, ok)
		}
	}
	if _, ok := objectMembers(`{"a":"`); ok {
		t.Error("open string")
	}
}
