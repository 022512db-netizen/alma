package herdrtranscript

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

// TestOpencodeHistoryGolden runs testdata/opencodehistory-cases.json,
// steps and calls, and compares each line to
// testdata/opencodehistory-golden.jsonl, which
// electron/herdr/opencodehistory.golden.test.ts writes from
// opencode-history.ts (HERDR_GOLDEN_UPDATE=1).
func TestOpencodeHistoryGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/opencodehistory-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := anyList(get(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/opencodehistory-golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	golden := strings.Split(strings.TrimSuffix(string(goldenRaw), "\n"), "\n")
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d lines, cases %d", len(golden), len(cases))
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The watchers hold the cases' databases open.
		ocMu.Lock()
		for _, k := range append([]string(nil), ocWatchers.keys...) {
			c, _ := ocWatchers.get(k)
			c.close()
			ocWatchers.del(k)
		}
		ocMu.Unlock()
	})
	esc := func(s string) string { return strings.Trim(jsonx.MarshalString(s), `"`) }
	for i, raw := range cases {
		dir := filepath.Join(root, "c"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		line := jsonx.NewObject()
		line.Set("name", get(raw, "name"))
		line.Set("out", ocRun(t, dir, csFill(raw, dir, "@HOME@")))
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc(dir), "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func ocLinesJSON(lines []OpencodeLine, ok bool) any {
	if !ok {
		return nil
	}
	out := []any{}
	for _, l := range lines {
		out = append(out, obj("key", l.Key, "line", l.Line))
	}
	return out
}

func ocRun(t *testing.T, dir string, c any) []any {
	t.Helper()
	var tabs *OpencodeTabStarts
	out := []any{}
	for _, step := range anyList(get(c, "steps")) {
		o := step.(*jsonx.Object)
		kind := o.Keys()[0]
		v := o.Val(kind)
		switch kind {
		case "sql":
			db, err := sql.Open("sqlite3", "file:"+filepath.Join(dir, csStr(get(v, "db"))))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(context.Background(), csStr(get(v, "exec"))); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		case "write":
			p := filepath.Join(dir, csStr(get(v, "path")))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(csStr(get(v, "text"))), 0o644); err != nil {
				t.Fatal(err)
			}
		case "mkdir":
			if err := os.MkdirAll(filepath.Join(dir, csStr(get(v, "path"))), 0o755); err != nil {
				t.Fatal(err)
			}
		case "rm":
			os.RemoveAll(filepath.Join(dir, csStr(v)))
		case "cat":
			b, err := os.ReadFile(filepath.Join(dir, csStr(v)))
			if err != nil {
				out = append(out, nil)
			} else {
				out = append(out, decode(b))
			}
		case "tool":
			name, input := OpencodeTool(csStr(get(v, "name")), get(v, "args").(*jsonx.Object))
			out = append(out, obj("name", name, "input", input))
		case "dataDir":
			out = append(out, OpencodeDataDir(csStr(get(v, "env")), csStr(get(v, "home"))))
		case "db":
			out = append(out, OpencodeDb(csStr(v)))
		case "winDir":
			out = append(out, OpencodeWinDir(csStr(v)))
		case "isCopy":
			out = append(out, IsOpencodeCopy(OpencodeCopiesDir()+csStr(v)))
		case "lines":
			out = append(out, ocLinesJSON(OpencodeLines(csStr(get(v, "db")), csStr(get(v, "id")))))
		case "copy":
			out = append(out, plOpt(OpencodeHistoryCopy(csStr(get(v, "id")), csStr(get(v, "db")), csStr(get(v, "dir")))))
		case "sessionIn":
			out = append(out, plOpt(OpencodeSessionIn(csStr(get(v, "db")), csStr(get(v, "cwd")), csStr(get(v, "platform")) == "win32", cfNum(get(v, "since")))))
		case "sessionFor":
			out = append(out, plOpt(OpencodeSessionFor(csStr(get(v, "cwd")), cfNum(get(v, "since")), csStr(get(v, "db")))))
		case "tabs":
			tabs = NewOpencodeTabStarts(cfNum(get(v, "born")), cfNum(get(v, "settle")), cfNum(get(v, "slack")), csStr(get(v, "kind")))
		case "since":
			out = append(out, tabs.Since(csStr(get(v, "pane")), csStr(get(v, "agent")), cfNum(get(v, "now"))))
		case "sinceN":
			for i := 0; i < int(cfNum(get(v, "n"))); i++ {
				tabs.Since(csStr(get(v, "prefix"))+strconv.Itoa(i), csStr(get(v, "agent")), cfNum(get(v, "now")))
			}
		default:
			t.Fatalf("unknown step %s", kind)
		}
	}
	return out
}

func TestOpencodeV2SessionPartAndTitleMatching(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "opencode.db")
	sqlDB, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec(`
		CREATE TABLE session_v2 (id text PRIMARY KEY, parent_id text, directory text NOT NULL, title text, time_updated integer NOT NULL, time_archived integer);
		CREATE TABLE session_message (id text PRIMARY KEY, session_id text NOT NULL, type text NOT NULL, seq integer NOT NULL, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL);
		CREATE TABLE session_part (message_id text NOT NULL, session_id text NOT NULL, ordinal integer NOT NULL, type text NOT NULL, call_id text, time_created integer NOT NULL, time_updated integer NOT NULL, data text NOT NULL, PRIMARY KEY (message_id, ordinal));
		INSERT INTO session_v2 VALUES ('ses_v24', NULL, '/work/probe', 'Fix Inertia flash data in Admin Order', 100, NULL);
		INSERT INTO session_message VALUES ('msg_u', 'ses_v24', 'user', 1, 0, 0, '{"time":{"created":1796401614945},"text":"check flash","files":[]}');
		INSERT INTO session_message VALUES ('msg_a', 'ses_v24', 'assistant', 2, 0, 0, '{"time":{"created":1796401614962,"completed":1796401629403},"model":{"id":"deepseek-v4.1-flash"},"content":[]}');
		INSERT INTO session_part VALUES ('msg_a', 'ses_v24', 0, 'reasoning', NULL, 0, 0, '{"type":"reasoning","text":"Check Order.","time":{"created":1796401620000}}');
		INSERT INTO session_part VALUES ('msg_a', 'ses_v24', 1, 'tool', 'call_stream', 0, 0, '{"type":"tool","id":"call_stream","name":"bash","state":{"status":"streaming","input":"{\"cmd"}}');
		INSERT INTO session_part VALUES ('msg_a', 'ses_v24', 2, 'tool', 'call_bash', 0, 0, '{"type":"tool","id":"call_bash","name":"bash","state":{"status":"completed","input":{"command":"npm run check"},"content":[{"type":"text","text":"pass"}],"metadata":{"exit":0}},"time":{"created":1796401621000,"completed":1796401622000}}');
		INSERT INTO session_part VALUES ('msg_a', 'ses_v24', 3, 'text', NULL, 0, 0, '{"text":"Done."}');
	`); err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()

	lines, ok := OpencodeLines(db, "ses_v24")
	if !ok {
		t.Fatal("OpencodeLines returned ok=false")
	}
	if len(lines) != 5 {
		t.Fatalf("expected 5 lines (user, thinking, tool_use, tool_result, text), got %d: %v", len(lines), lines)
	}
	if lines[0].Key != "msg_u" || lines[1].Key != "msg_a:0" || lines[2].Key != "msg_a:2:use" || lines[3].Key != "msg_a:2:result" || lines[4].Key != "msg_a:3" {
		t.Fatalf("unexpected line keys: %v %v %v %v %v", lines[0].Key, lines[1].Key, lines[2].Key, lines[3].Key, lines[4].Key)
	}
	if !OpencodeTitleMatches("OC | Fix Inertia flash data in Admin Order", "Fix Inertia flash data in Admin Order") {
		t.Fatal("expected exact OC title match")
	}
	if !OpencodeTitleMatches("OC | Fix Inertia flash data…", "Fix Inertia flash data in Admin Order") {
		t.Fatal("expected truncated OC title match")
	}
	if OpencodeTitleMatches("OpenCode", "OpenCode") {
		t.Fatal("plain OpenCode title should not match")
	}
}

// A pane whose agent herdr misses for a look keeps its fence; none for
// longer, or another agent, starts afresh (Discord: lingran).
func TestOpencodeTabStartsKeepFenceOverALapse(t *testing.T) {
	s := NewOpencodeTabStarts(0, 10, 2_000, "grok")
	if got := s.Since("g", "grok", 100_000); got != 98_000 {
		t.Fatalf("first look %v", got)
	}
	if got := s.Since("g", "", 200_000); got != 0 {
		t.Fatalf("no agent %v", got)
	}
	if got := s.Since("g", "grok", 210_000); got != 98_000 {
		t.Fatalf("after a short lapse %v, want the first fence", got)
	}
	s.Since("g", "", 300_000)
	s.Since("g", "", 330_000)
	if got := s.Since("g", "grok", 330_000); got != 328_000 {
		t.Fatalf("after a long lapse %v, want a new fence", got)
	}
	s.Since("g", "opencode", 340_000)
	if got := s.Since("g", "grok", 341_000); got != 339_000 {
		t.Fatalf("after another agent %v, want a new fence", got)
	}
}
