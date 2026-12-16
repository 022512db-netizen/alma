package snapshots

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func ignores(pattern, path string) bool {
	src, ok := compileIgnoreGlob(pattern)
	return ok && regexp.MustCompile(src).MatchString(path)
}

// snapshotIgnore.test.ts's cases.
func TestCompileIgnoreGlob(t *testing.T) {
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"*.log", "debug.log", true}, {"*.log", "logs/app/debug.log", true}, {"*.log", "debug.log.txt", false},
		{"secret", "a/secret", true}, {"secret", "a/secret/key.pem", true}, {"secret", "a/secrets", false},
		{"data/", "src/data", true},
		{"data/raw", "data/raw", true}, {"data/raw", "data/raw/x.csv", true}, {"data/raw", "src/data/raw", false},
		{"/models", "models/a.bin", true}, {"/models", "src/models", false},
		{"datasets/**", "datasets", true}, {"datasets/**", "datasets/a/b.parquet", true}, {"datasets/**", "src/datasets", false},
		{"**/fixtures", "fixtures", true}, {"**/fixtures", "a/b/fixtures/x.json", true},
		{"a/**/b", "a/b", true}, {"a/**/b", "a/x/y/b", true}, {"a/*/b", "a/x/b", true}, {"a/*/b", "a/x/y/b", false},
		{"file?.txt", "file1.txt", true}, {"*.[ch]", "src/main.c", true}, {"*.[ch]", "src/main.go", false},
		{"a.b", "aXb", false}, {"[!a]x", "bx", true}, {"[!a]x", "ax", false},
	}
	for _, c := range cases {
		if got := ignores(c.pattern, c.path); got != c.want {
			t.Errorf("%q on %q = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
	for _, p := range []any{"", "   ", "# note", "!keep.log", "/", float64(42)} {
		if _, ok := compileIgnoreGlob(p); ok {
			t.Errorf("%v compiled", p)
		}
	}
	if g := CompileIgnoreGlobs("*.log"); len(g) != 0 {
		t.Errorf("string patterns: %d", len(g))
	}
	if g := CompileIgnoreGlobs([]any{"*.log", float64(7), "", "tmp"}); len(g) != 2 {
		t.Errorf("mixed patterns: %d", len(g))
	}
	if g := CompileIgnoreGlobs([]any{"*.log", "[z-a]"}); g != nil {
		t.Errorf("an uncompilable glob kept %d", len(g))
	}
}

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, p string) any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonx.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCreate(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "hello")
	write(t, root, "src/main.go", "package x")
	write(t, root, "layout.tsx", "ignored by /out/")
	write(t, root, "node_modules/x/y.js", "ignored")
	write(t, root, "app.log", "ignored by config")
	write(t, root, ".gitignore", "foo")
	s := Get(root)
	if Get(root) != s {
		t.Fatal("Get made two services for one root")
	}
	one, err := s.Create("first")
	if err != nil {
		t.Fatal(err)
	}
	if one.Added != 2 || one.ParentID != nil {
		t.Fatalf("first: %+v", one)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".gitignore")); string(b) != "foo" {
		t.Errorf(".gitignore %q (non-git dir must stay untouched)", b)
	}
	cfg, _ := os.ReadFile(filepath.Join(root, ".alma-snapshots/config.json"))
	if want := "{\n  \"version\": 1,\n  \"ignorePatterns\": [\n    \"node_modules/**\",\n    \".git/**\",\n    \"dist/**\",\n    \"build/**\",\n    \".next/**\",\n    \"*.log\"\n  ]\n}"; string(cfg) != want {
		t.Errorf("config.json %q", cfg)
	}
	write(t, root, "a.txt", "changed")
	write(t, root, "b.txt", "new")
	os.Remove(filepath.Join(root, "src/main.go"))
	two, err := s.Create("second")
	if err != nil {
		t.Fatal(err)
	}
	if two.Added != 1 || two.Modified != 1 || two.Deleted != 1 || two.ParentID != one.ID {
		t.Fatalf("second: %+v (first %s)", two, one.ID)
	}
	snap, _ := jsonx.AsObject(readJSON(t, filepath.Join(root, ".alma-snapshots/snapshots", two.ID+".json")))
	if got := snap.Keys(); len(got) != 6 || got[0] != "id" || got[5] != "index" {
		t.Errorf("snapshot keys %v", got)
	}
	idx, _ := jsonx.AsObject(snap.Val("index"))
	if idx.Len() != 2 {
		t.Errorf("index %s", jsonx.MarshalString(idx))
	}
	hash, _ := idx.Val("a.txt").(string)
	gz, err := os.ReadFile(filepath.Join(root, ".alma-snapshots/objects", hash[:2], hash[2:]))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := io.ReadAll(zr); string(body) != "changed" {
		t.Errorf("a.txt object %q", body)
	}
	hist, _ := readJSON(t, filepath.Join(root, ".alma-snapshots/history.json")).([]any)
	if len(hist) != 2 {
		t.Fatalf("history %d", len(hist))
	}
	if m, _ := jsonx.AsObject(hist[1]); m.Has("index") || m.Val("id") != two.ID {
		t.Errorf("history[1] %s", jsonx.MarshalString(m))
	}
}

func TestCreateTooLargeAndShared(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"a", "b", "c"} {
		write(t, root, n, n)
	}
	defer func(n int) { MaxSnapshotFiles = n }(MaxSnapshotFiles)
	MaxSnapshotFiles = 2
	s := Get(root)
	if _, err := s.Create("x"); err == nil {
		t.Fatal("a too-large workspace was snapshotted")
	}
	MaxSnapshotFiles = 100
	if _, err := s.Create("x"); err == nil {
		t.Fatal("the too-large backoff did not hold")
	}
	s.tooLargeAt = s.tooLargeAt.Add(-tooLargeRetry)
	var wg sync.WaitGroup
	ids := make([]string, 4)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if snap, err := s.Create("y"); err == nil {
				ids[i] = snap.ID
			}
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" {
			t.Fatalf("a concurrent create failed: %v", ids)
		}
	}
}

// TestCreateAfterWorkspaceTrashed: a deleted thread's workspace goes to the
// trash and a new thread of the same title gets the same path; the Service
// Get keeps for that root snapshots it again from scratch.
func TestCreateAfterWorkspaceTrashed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ok-8")
	write(t, root, "a.txt", "hello")
	s := Get(root)
	if _, err := s.Create("first"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	write(t, root, "b.txt", "new")
	snap, err := s.Create("again")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Added != 1 || snap.Deleted != 0 || snap.ParentID != nil {
		t.Fatalf("after the trash: %+v", snap)
	}
	if _, err := os.Stat(filepath.Join(root, ".alma-snapshots/snapshots", snap.ID+".json")); err != nil {
		t.Fatal(err)
	}
}
