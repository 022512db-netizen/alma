package skills

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestScanDirKeptSkillMds: a SKILL.md kept by size and mtime gives what
// reading it gives; a change of either is read again, a fresh one is not
// kept, and what one scan's caller does to a skill leaves the next scan's.
func TestScanDirKeptSkillMds(t *testing.T) {
	dir := t.TempDir()
	d := filepath.Join(dir, "one")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, "SKILL.md")
	old := time.Now().Add(-time.Hour)
	write := func(s string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	scan := func() *jsonx.Object {
		t.Helper()
		l := scanDir(dir, "personal")
		if len(l) != 1 {
			t.Fatalf("%d skills", len(l))
		}
		return l[0]
	}
	same := func(a, b *jsonx.Object) {
		t.Helper()
		if x, y := string(jsonx.Marshal(a)), string(jsonx.Marshal(b)); x != y {
			t.Fatalf("\n%s\n%s", x, y)
		}
	}
	const md = "---\nname: a\ndescription: first\nmetadata:\n  v: 1\nallowed-tools: [Bash, Read]\n---\nbody one\n"
	write(md, old)
	first := scan()
	if _, ok := skillMds.m[f]; !ok {
		t.Fatal("not kept")
	}
	// Kept: the same, and changing what a scan gave leaves the next one's.
	first.Val("metadata").(*jsonx.Object).Set("v", 2)
	first.Val("allowedTools").([]any)[0] = "Edit"
	again := scan()
	if v := again.Val("metadata").(*jsonx.Object).Val("v"); v != float64(1) {
		t.Fatalf("metadata.v = %v", v)
	}
	if v := again.Val("allowedTools").([]any)[0]; v != "Bash" {
		t.Fatalf("allowedTools[0] = %v", v)
	}
	fresh := scanDirUncached(t, dir)
	same(again, fresh)
	// Another mtime, same size: read again.
	write("---\nname: a\ndescription: secnd\nmetadata:\n  v: 1\nallowed-tools: [Bash, Read]\n---\nbody one\n", old.Add(time.Second))
	if got := scan().Val("description"); got != "secnd" {
		t.Fatalf("description %v", got)
	}
	// Another size, same mtime: read again.
	write("---\nname: a\ndescription: third one\n---\nbody\n", old.Add(time.Second))
	if got := scan().Val("description"); got != "third one" {
		t.Fatalf("description %v", got)
	}
	// One that no longer parses: no skill, kept as such.
	write("no frontmatter", old)
	if l := scanDir(dir, "personal"); len(l) != 0 {
		t.Fatalf("%d skills", len(l))
	}
	// A fresh mtime is not kept.
	write(md, time.Now())
	same(scan(), scanDirUncached(t, dir))
	if _, ok := skillMds.m[f]; ok {
		t.Fatal("a fresh SKILL.md kept")
	}
}

// scanDirUncached is scanDir with nothing kept.
func scanDirUncached(t *testing.T, dir string) *jsonx.Object {
	t.Helper()
	skillMds.Lock()
	saved := skillMds.m
	skillMds.m = map[string]*skillMd{}
	skillMds.Unlock()
	defer func() {
		skillMds.Lock()
		skillMds.m = saved
		skillMds.Unlock()
	}()
	l := scanDir(dir, "personal")
	if len(l) != 1 {
		t.Fatalf("%d skills", len(l))
	}
	return l[0]
}
