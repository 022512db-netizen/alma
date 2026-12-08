package herdrtranscript

import (
	"context"
	"database/sql"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestAgyHistoryGolden runs testdata/agyhistory-cases.json, steps and
// calls, and compares each line to testdata/agyhistory-golden.jsonl, which
// electron/herdr/agyhistory.golden.test.ts writes from agy-history.ts
// (HERDR_GOLDEN_UPDATE=1).
func TestAgyHistoryGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/agyhistory-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonx.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	cases := anyList(get(doc, "cases"))
	goldenRaw, err := os.ReadFile("testdata/agyhistory-golden.jsonl")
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
		line.Set("out", agRun(t, dir, csFill(raw, dir, "@HOME@")))
		got := strings.ReplaceAll(jsonx.MarshalString(line), esc(dir), "@DIR@")
		if got != golden[i] {
			t.Errorf("case %d:\n go: %s\n ts: %s", i, got, golden[i])
		}
	}
}

func agRun(t *testing.T, dir string, c any) []any {
	t.Helper()
	out := []any{}
	for _, step := range anyList(get(c, "steps")) {
		o := step.(*jsonx.Object)
		kind := o.Keys()[0]
		v := o.Val(kind)
		switch kind {
		case "sql":
			p := filepath.Join(dir, csStr(get(v, "db")))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite3", "file:"+p)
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
		case "touch":
			at := time.UnixMilli(int64(cfNum(get(v, "mtime"))))
			if err := os.Chtimes(filepath.Join(dir, csStr(get(v, "path"))), at, at); err != nil {
				t.Fatal(err)
			}
		case "mkdir":
			if err := os.MkdirAll(filepath.Join(dir, csStr(v)), 0o755); err != nil {
				t.Fatal(err)
			}
		case "cat":
			b, err := os.ReadFile(filepath.Join(dir, csStr(v)))
			if err != nil {
				out = append(out, nil)
			} else {
				out = append(out, decode(b))
			}
		case "ls":
			out = append(out, plList(filepath.Join(dir, csStr(v))))
		case "pb":
			b, err := hex.DecodeString(csStr(v))
			if err != nil {
				t.Fatal(err)
			}
			m := ParsePbFields(b)
			if m == nil {
				out = append(out, nil)
				break
			}
			fields := []any{}
			for _, f := range m.Order {
				vals := []any{}
				for _, x := range m.Vals[f] {
					if bs, ok := x.([]byte); ok {
						vals = append(vals, obj("hex", hex.EncodeToString(bs)))
					} else {
						vals = append(vals, x)
					}
				}
				fields = append(fields, []any{f, vals})
			}
			out = append(out, fields)
		case "step":
			b, err := hex.DecodeString(csStr(get(v, "hex")))
			if err != nil {
				t.Fatal(err)
			}
			s, err := AgyHistoryStep(cfNum(get(v, "index")), cfNum(get(v, "type")), b)
			switch {
			case err != nil:
				out = append(out, "throw")
			case s == nil:
				out = append(out, nil)
			default:
				out = append(out, s)
			}
		case "dbOf":
			out = append(out, AgyDbOf(csStr(v)))
		case "lines":
			before := math.Inf(1)
			if f, ok := get(v, "before").(float64); ok {
				before = f
			}
			out = append(out, decode(AgyHistoryLines(csStr(get(v, "db")), before)))
		case "copy":
			out = append(out, plOpt(AgyHistoryCopy(csStr(get(v, "id")), csStrs(get(v, "roots")), csStr(get(v, "dir")))))
		case "isCopy":
			out = append(out, IsAgyHistoryCopy(AgyCopiesDir()+csStr(v)))
		case "isCopyAbs":
			out = append(out, IsAgyHistoryCopy(csStr(v)))
		default:
			t.Fatalf("unknown step %s", kind)
		}
	}
	return out
}
