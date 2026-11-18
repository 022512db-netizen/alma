package turns

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

func TestNativeGlob(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a.ts", "b.js", ".env", "src/x.ts", "src/y.tsx", "src/.hidden/z.ts", "src/deep/w.ts", "lib/q.ts", "lib/r.md", "odd name.txt", "foo+bar@1.txt", "x.min.js", "src/deep/more/v.go"} {
		p := filepath.Join(root, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	os.Mkdir(filepath.Join(root, "empty"), 0o755)
	os.Symlink(filepath.Join(root, "src"), filepath.Join(root, "srclink"))
	w := &nativeWorkspace{root: root}
	// fast-glob's matches for the same tree (scripts/fg-probe.mjs).
	want := map[string][]string{
		"*":                   {".env", "a.ts", "b.js", "empty", "foo+bar@1.txt", "lib", "odd name.txt", "src", "srclink", "x.min.js"},
		"**":                  {".env", "a.ts", "b.js", "empty", "foo+bar@1.txt", "lib", "lib/q.ts", "lib/r.md", "odd name.txt", "src", "src/.hidden", "src/.hidden/z.ts", "src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts", "src/x.ts", "src/y.tsx", "srclink", "x.min.js"},
		"*.ts":                {"a.ts"},
		"**/*.ts":             {"a.ts", "lib/q.ts", "src/.hidden/z.ts", "src/deep/w.ts", "src/x.ts"},
		"src/**":              {"src/.hidden", "src/.hidden/z.ts", "src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts", "src/x.ts", "src/y.tsx"},
		"**/src/**":           {"src", "src/.hidden", "src/.hidden/z.ts", "src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts", "src/x.ts", "src/y.tsx"},
		"src/*":               {"src/.hidden", "src/deep", "src/x.ts", "src/y.tsx"},
		"{src,lib}/**":        {"lib/q.ts", "lib/r.md", "src/.hidden", "src/.hidden/z.ts", "src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts", "src/x.ts", "src/y.tsx"},
		"{src,lib}/*.{ts,md}": {"lib/q.ts", "lib/r.md", "src/x.ts"},
		"src/**/*.ts":         {"src/.hidden/z.ts", "src/deep/w.ts", "src/x.ts"},
		"**/deep":             {"src/deep"},
		"**/deep/**":          {"src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts"},
		"?.ts":                {"a.ts"},
		"[ab].*":              {"a.ts", "b.js"},
		"[!ab].*":             {"x.min.js"},
		"[^ab].*":             {"x.min.js"},
		"*.TS":                {},
		"src":                 {"src"},
		"nope/**":             {},
		"./src/*":             {"src/.hidden", "src/deep", "src/x.ts", "src/y.tsx"},
		"**/.hidden":          {"src/.hidden"},
		"a*b*":                {},
		"**/*.min.js":         {"x.min.js"},
		"*+*":                 {"foo+bar@1.txt"},
		"*@*":                 {"foo+bar@1.txt"},
		"srclink/**":          {"srclink/.hidden", "srclink/.hidden/z.ts", "srclink/deep", "srclink/deep/more", "srclink/deep/more/v.go", "srclink/deep/w.ts", "srclink/x.ts", "srclink/y.tsx"},
		"srclink":             {"srclink"},
		"**/*":                {".env", "a.ts", "b.js", "empty", "foo+bar@1.txt", "lib", "lib/q.ts", "lib/r.md", "odd name.txt", "src", "src/.hidden", "src/.hidden/z.ts", "src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts", "src/x.ts", "src/y.tsx", "srclink", "x.min.js"},
		"src/{x,y}.ts*":       {"src/x.ts", "src/y.tsx"},
		"{a,b}.{ts,js}":       {"a.ts", "b.js"},
		"src/deep/**/*.go":    {"src/deep/more/v.go"},
		"**/more":             {"src/deep/more"},
		"x.*.js":              {"x.min.js"},
		"{,src/}*.ts":         {"a.ts", "src/x.ts"},
		"[a-c]*":              {"a.ts", "b.js"},
		"*.{ts}":              {},
		"src/**/**/*.go":      {"src/deep/more/v.go"},
		"**/**":               {".env", "a.ts", "b.js", "empty", "foo+bar@1.txt", "lib", "lib/q.ts", "lib/r.md", "odd name.txt", "src", "src/.hidden", "src/.hidden/z.ts", "src/deep", "src/deep/more", "src/deep/more/v.go", "src/deep/w.ts", "src/x.ts", "src/y.tsx", "srclink", "x.min.js"},
	}
	for pat, exp := range want {
		out, err := w.glob(context.Background(), jsjson.Obj("pattern", pat, "limit", float64(2000), "includeStats", false))
		if err != nil {
			t.Errorf("%s: %v", pat, err)
			continue
		}
		var got []string
		ms, _ := out.(*jsjson.Object).Get("matches")
		for _, m := range ms.([]any) {
			got = append(got, m.(*jsjson.Object).GetString("path"))
		}
		sort.Strings(got)
		for i := range exp {
			exp[i] = filepath.FromSlash(exp[i])
		}
		if strings.Join(got, ",") != strings.Join(exp, ",") {
			t.Errorf("%s:\n got %v\nwant %v", pat, got, exp)
		}
	}
	for _, pat := range []string{"src/**/", "!*.ts", "@(a|b).ts", "{1..3}.ts", "../x", "/abs/*", "a\\*", "[[:alpha:]]*", "{a,b"} {
		if _, err := w.glob(context.Background(), jsjson.Obj("pattern", pat)); err != errNativeFallback {
			t.Errorf("%s: want fallback, got %v", pat, err)
		}
	}
	out, _ := w.glob(context.Background(), jsjson.Obj("pattern", "src/*", "path", ".", "limit", float64(1)))
	msv, _ := out.(*jsjson.Object).Get("matches")
	ms := msv.([]any)
	if len(ms) != 1 {
		t.Fatalf("limit: %d", len(ms))
	}
	m := ms[0].(*jsjson.Object)
	if k := m.Keys(); strings.Join(k, ",") != "path,type,modifiedAt" || m.GetString("type") != "directory" {
		t.Errorf("dir entry: %s", jsjson.MarshalString(m))
	}
	out, _ = w.glob(context.Background(), jsjson.Obj("pattern", "*", "path", "src/deep"))
	if s := jsjson.MarshalString(out); !strings.HasPrefix(s, osPaths(`{"cwd":"src/deep","pattern":"*","matches":[{"path":"src/deep/more","type":"directory","modifiedAt":"`, "src/deep/more", "src/deep")) ||
		!strings.Contains(s, osPaths(`{"path":"src/deep/w.ts","type":"file","size":1,"modifiedAt":"`, "src/deep/w.ts")) {
		t.Errorf("cwd: %s", s)
	}
	if got := jsISOTime(time.Date(2026, 1, 2, 3, 4, 5, 678_900_000, time.UTC)); got != "2026-01-02T03:04:05.678Z" {
		t.Errorf("jsISOTime %s", got)
	}
}
