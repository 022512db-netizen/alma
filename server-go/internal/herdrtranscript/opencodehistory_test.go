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
