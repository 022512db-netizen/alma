package herdrtranscript

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodepath"
)

// TestGrokHistoryGolden runs testdata/grokhistory-cases.json, steps and
// calls, and compares each line to testdata/grokhistory-golden.jsonl,
// which electron/herdr/grokhistory.golden.test.ts writes from
// grok-history.ts (HERDR_GOLDEN_UPDATE=1).
func TestGrokHistoryGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/grokhistory-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := anyList(get(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/grokhistory-golden.jsonl")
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
	esc := func(s string) string { return strings.Trim(jsonx.MarshalString(s), `"`) }
	for i, raw := range cases {
		dir := filepath.Join(root, "c"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		line := jsonx.NewObject()
		line.Set("name", get(raw, "name"))
		line.Set("out", ghRun(t, dir, csFill(raw, dir, "@HOME@")))
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc(dir), "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func ghTouch(t *testing.T, p string, v any) {
	t.Helper()
	if m, ok := get(v, "mtime").(float64); ok {
		at := time.UnixMilli(int64(m))
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func ghRun(t *testing.T, dir string, c any) []any {
	t.Helper()
	out := []any{}
	for _, step := range anyList(get(c, "steps")) {
		o := step.(*jsonx.Object)
		kind := o.Keys()[0]
		v := o.Val(kind)
		switch kind {
		case "write":
			p := filepath.Join(dir, csStr(get(v, "path")))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(plText(v)), 0o644); err != nil {
				t.Fatal(err)
			}
			ghTouch(t, p, v)
		case "append":
			p := filepath.Join(dir, csStr(get(v, "path")))
			f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString(plText(v)); err != nil {
				t.Fatal(err)
			}
			f.Close()
			ghTouch(t, p, v)
		case "mkdir":
			p := filepath.Join(dir, csStr(get(v, "path")))
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			ghTouch(t, p, v)
		case "touch":
			ghTouch(t, filepath.Join(dir, csStr(get(v, "path"))), v)
		case "rm":
			os.RemoveAll(filepath.Join(dir, csStr(v)))
		case "home":
			out = append(out, GrokHome(csStr(get(v, "env")), csStr(get(v, "home"))))
		case "sessionsDir":
			out = append(out, GrokSessionsDir(csStr(v)))
		case "tool":
			name, input := GrokTool(csStr(get(v, "name")), grokObj(get(v, "args")))
			out = append(out, obj("name", name, "input", input))
		case "userText":
			out = append(out, plOpt(GrokUserText(grokObj(v))))
		case "lines":
			lines, ok := GrokLines(csStr(v))
			if !ok {
				out = append(out, nil)
				break
			}
			list := []any{}
			for _, l := range lines {
				list = append(list, obj("key", l.Key, "line", l.Line))
			}
			out = append(out, list)
		case "normalize":
			list := []any{}
			for _, p := range anyList(v) {
				list = append(list, nodepath.Win32Normalize(csStr(p)))
			}
			out = append(out, list)
		case "sameDir":
			l := anyList(v)
			out = append(out, GrokSameDir(csStr(l[0]), csStr(l[1]), csStr(l[2]) == "win32"))
		case "sessionDir":
			out = append(out, plOpt(GrokSessionDir(csStr(get(v, "id")), csStr(get(v, "sessions")))))
		case "sessionIn":
			out = append(out, plOpt(GrokSessionIn(csStr(get(v, "cwd")), cfNum(get(v, "since")), csStr(get(v, "sessions")), csStr(get(v, "platform")) == "win32")))
		case "sessionFor":
			out = append(out, plOpt(GrokSessionFor(csStr(get(v, "cwd")), cfNum(get(v, "since")), csStr(get(v, "sessions")), cfNum(get(v, "now")))))
		case "copy":
			out = append(out, plOpt(GrokHistoryCopy(csStr(get(v, "id")), csStr(get(v, "sessions")), csStr(get(v, "dir")))))
		case "cat":
			b, err := os.ReadFile(filepath.Join(dir, csStr(v)))
			if err != nil {
				out = append(out, nil)
			} else {
				out = append(out, decode(b))
			}
		default:
			t.Fatalf("unknown step %s", kind)
		}
	}
	return out
}
