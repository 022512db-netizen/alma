package herdrtranscript

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMayHoldUser: no line that gives a message of the user's is ever
// passed over, in every fixture of every agent, and the lines a long
// session is made of are.
func TestMayHoldUser(t *testing.T) {
	SetLenient(true)
	defer SetLenient(false)
	dir := t.TempDir()
	user, passed := 0, 0
	filepath.Walk("testdata/fixtures", func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".jsonl") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel("testdata/fixtures", p)
		tr := &Transcript{Path: p, Format: fixtureFormat(rel), Images: NewImageStore(filepath.Join(dir, "images"))}
		for i, line := range bytes.Split(raw, []byte("\n")) {
			items, err := tr.Parse(line, nil)
			if err != nil {
				continue
			}
			has := false
			for _, it := range items {
				has = has || it.Kind == "user"
			}
			may := tr.MayHoldUser(line)
			if has {
				user++
			}
			if !may {
				passed++
			}
			if has && !may {
				t.Errorf("%s:%d holds a message and was passed over: %s", rel, i+1, clip(string(line), 0))
			}
		}
		return nil
	})
	if user < 50 || passed < 50 {
		t.Fatalf("%d lines with a message and %d passed over: the fixtures no longer tell", user, passed)
	}

	claude := &Transcript{Format: Claude}
	for _, c := range []struct {
		line string
		may  bool
	}{
		{`{"type":"user","message":{"role":"user","content":"why \"type\":\"tool_result\" here?"}}`, true},
		{`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"x"},{"type":"text","text":"and stop"}]}}`, true},
		{`{"type":"user","message":{"role":"user","content":[{"text":"and stop","type":"text"},{"type":"tool_result","tool_use_id":"t"}]}}`, true},
		{`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t"},{"type":"image","source":{}}]}}`, true},
		{`{"type":"attachment","attachment":{"type":"queued_command","prompt":"also"}}`, true},
		{`{"type":"system","subtype":"local_command","content":"<command-name>/x</command-name>"}`, true},
		// A command's output, and a file read.
		{`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"\"type\":\"text\",\"text\":1"}]}}`, false},
		{`{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t","type":"tool_result","content":"1"}]},"toolUseResult":{"type":"text","file":{"content":"1"}}}`, false},
		{`{"message":{"role":"assistant","content":[{"type":"text","text":"done"}]},"type":"assistant","userType":"external"}`, false},
		// A picture or words a tool gave, an agent's own progress.
		{`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"text","text":"a \\"},{"type":"image","source":{}}]}]}}`, false},
		{`{"message":{"role":"user","content":[{"tool_use_id":"t","type":"tool_result","content":"]}\""},{"type":"tool_result"}]},"type":"user","toolUseResult":[{"type":"text","text":"x"}]}`, false},
		{`{"type":"progress","data":{"message":{"type":"user","message":{"role":"user","content":"x"}}}}`, false},
		{`{"type":"attachment","attachment":{"type":"file","content":{"type":"text","text":"\"user\""}},"userType":"external"}`, false},
		// Not what an agent writes: Parse is asked.
		{`{"message":{"role":"user","content":"x"}}`, true},
		{` {"type" : "user" , "message" : {"content" : [ {"type":"tool_result"} , 1 ] } }`, true},
		{`{"type":"user","message":{"content":[`, true},
		{`{"a":"b`, true},
		{``, true},
	} {
		if got := claude.MayHoldUser([]byte(c.line)); got != c.may {
			t.Errorf("MayHoldUser = %v, want %v: %s", got, c.may, c.line)
		}
	}
}

// TestClaudeWants: the marks told in one pass are those searched for one by
// one (the test foldClaudeLine had).
func TestClaudeWants(t *testing.T) {
	oneByOne := func(pending bool, b []byte) bool {
		result := bytes.Contains(b, []byte("tool_result"))
		if result && pending || !result && bytes.Contains(b, userMark) {
			return true
		}
		for _, m := range []string{"goal_status", "ScheduleWakeup", "Cron", "session_cron_carry"} {
			if bytes.Contains(b, []byte(m)) {
				return true
			}
		}
		return false
	}
	parts := []string{"tool_result", "goal_status", "ScheduleWakeup", "Cron", "session_cron_carry", `"type":"user"`, "tool_use", "_", "__", "session_cron", "tool_resul", "goal", "x"}
	n := 0
	for i := 0; i < 1<<len(parts); i++ {
		var line []byte
		for k, p := range parts {
			if i&(1<<k) != 0 {
				line = append(line, p...)
			}
		}
		for _, pending := range []bool{false, true} {
			s := &claudeState{pending: map[string]pendingCall{}}
			if pending {
				s.pending["t"] = pendingCall{}
			}
			want := oneByOne(pending, line)
			if want {
				n++
			}
			if got := claudeWants(s, line); got != want {
				t.Fatalf("claudeWants(pending %v, %q) = %v, want %v", pending, line, got, want)
			}
		}
	}
	if n == 0 {
		t.Fatal("nothing wanted")
	}
}
