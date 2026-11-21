package app

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

var (
	time1 = time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	time2 = time1.Add(time.Minute)
)

func TestOutReplyLinks(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"dist/app.zip", "store/listing.md", "a b.md", "notes.md"} {
		p := filepath.Join(dir, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o755)
	os.WriteFile(filepath.Join(home, "h.txt"), []byte("x"), 0o644)
	text := "Built `" + filepath.Join(dir, "dist/app.zip") + "`; copy in `store/listing.md:3` and pictures in `store/`.\n" +
		"See [the notes](notes.md#L2) and [spaced](<a b.md>), [web](https://x.dev/a.md), `missing.md`, `~/h.txt`.\n" +
		"```\nnotes.md `store/listing.md`\n```\n" +
		"Again: `store/listing.md`."
	got := outReplyLinks(text, dir, home)
	want := []string{
		filepath.Join(dir, "dist/app.zip"),
		filepath.Join(dir, "store/listing.md"),
		filepath.Join(dir, "notes.md"),
		filepath.Join(dir, "a b.md"),
		filepath.Join(home, "h.txt"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links\n got %q\nwant %q", got, want)
	}
	if l := outReplyLinks("no links here", dir, home); l != nil {
		t.Errorf("plain text gave %q", l)
	}
}

func TestOutCollectorOneFileTwoNames(t *testing.T) {
	col := outCollector{cwd: "/w", home: "/h"}
	col.add(outCallRes{files: []hdcChangedFile{{path: "src/a.go", add: 3}}}, time1, "")
	col.link("/w/src/a.go", time2, "")
	col.link("/w/out.zip", time2, "")
	if len(col.files) != 2 || col.files[0].add != 3 || !col.files[0].at.Equal(time1) {
		t.Errorf("files %+v", col.files)
	}
}

func TestNSIconPNG(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	f := filepath.Join(t.TempDir(), "a.go")
	os.WriteFile(f, []byte("package a"), 0o644)
	for _, c := range []struct {
		key    string
		byType bool
	}{{f, false}, {"zip", true}} {
		b := nsIconPNG(c.key, c.byType, 128)
		if len(b) < 8 || string(b[1:4]) != "PNG" {
			t.Errorf("%s: no PNG (%d bytes)", c.key, len(b))
		}
	}
}
