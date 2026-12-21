package herdrtranscript

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// withSpanChunk reads spans n bytes at a time for the test, and scribbles
// on a span's buffer before it is read into again: a parser that kept a
// line's bytes past the line gives other items.
func withSpanChunk(t *testing.T, n int64) {
	t.Helper()
	was, wasHook := spanChunk, spanReused
	spanChunk = n
	spanReused = func(b []byte) {
		for i := range b {
			b[i] = '#'
		}
	}
	t.Cleanup(func() { spanChunk, spanReused = was, wasHook })
}

// TestGoldenStreamed is TestGolden with the file read a few bytes at a
// time: lines across stretches, lines longer than one.
func TestGoldenStreamed(t *testing.T) {
	for _, n := range []int64{1, 7, 100, 4096} {
		t.Run(strconv.FormatInt(n, 10), func(t *testing.T) {
			withSpanChunk(t, n)
			TestGolden(t)
		})
	}
}

func fixtureFormat(rel string) string {
	switch {
	case strings.HasPrefix(rel, "agy/"):
		return Agy
	case strings.HasPrefix(rel, "codex"):
		return Codex
	case strings.HasPrefix(rel, "pi"), strings.HasPrefix(rel, "omp"):
		return Pi
	}
	return Claude
}

// TestSpanParsesLikeBuffer: every fixture, parsed as it is read in small
// stretches, gives the items the whole buffer does, and so do readBefore's
// pages.
func TestSpanParsesLikeBuffer(t *testing.T) {
	var files []string
	filepath.Walk("testdata/fixtures", func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	if len(files) < 20 {
		t.Fatalf("only %d fixtures", len(files))
	}
	dir := t.TempDir()
	for _, p := range files {
		rel, _ := filepath.Rel("testdata/fixtures", p)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		// With and without a last newline, and with CRLF lines.
		variants := map[string][]byte{
			"":      raw,
			"-cut":  []byte(strings.TrimSuffix(string(raw), "\n")),
			"-crlf": []byte(strings.ReplaceAll(string(raw), "\n", "\r\n")),
		}
		for suffix, body := range variants {
			file := filepath.Join(dir, strings.ReplaceAll(rel, "/", "_")+suffix)
			if err := os.WriteFile(file, body, 0o644); err != nil {
				t.Fatal(err)
			}
			format := fixtureFormat(rel)
			tr := func() *Transcript {
				return &Transcript{Path: file, Format: format, Images: NewImageStore(filepath.Join(dir, "images"))}
			}
			whole := orUnsure(func() string { return jsonx.MarshalString(ItemsJS(tr().parseAt(body, nil, 0))) })
			var pages []string
			for _, want := range []int{1, 3, 10, math.MaxInt32, math.MaxInt} {
				pages = append(pages, pageJSON(tr(), want))
			}
			for _, n := range []int64{1, 2, 5, 64, 1000} {
				t.Run(rel+suffix+"/"+strconv.FormatInt(n, 10), func(t *testing.T) {
					withSpanChunk(t, n)
					f, err := os.Open(file)
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					src := &span{f: f, n: int64(len(body))}
					got := orUnsure(func() string { return jsonx.MarshalString(ItemsJS(tr().parseSpan(src, nil, 0))) })
					if src.err != nil {
						t.Fatal(src.err)
					}
					if got != whole {
						t.Errorf("streamed items differ:\n got  %s\n want %s", clip(got, 0), clip(whole, 0))
					}
					for i, want := range []int{1, 3, 10, math.MaxInt32, math.MaxInt} {
						if got := pageJSON(tr(), want); got != pages[i] {
							t.Errorf("ReadBefore(-1, %d) differs:\n got  %s\n want %s", want, clip(got, 0), clip(pages[i], 0))
						}
					}
				})
			}
		}
	}
}

// TestSpanLines: a span of a file yields linesAt's lines and offsets,
// from inside the file, whatever the stretch.
func TestSpanLines(t *testing.T) {
	body := "a\n\nbcd\r\n" + strings.Repeat("x", 300) + "\nlast"
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for off := 0; off < len(body); off += 3 {
		for end := off; end <= len(body); end += 5 {
			var want []string
			linesAt([]byte(body[off:end]), func(line []byte, pos int) {
				want = append(want, strconv.Itoa(pos)+":"+string(line))
			})
			for _, n := range []int64{1, 4, 64, 1 << 20} {
				withSpanChunk(t, n)
				var got []string
				src := &span{f: f, off: int64(off), n: int64(end - off)}
				src.each(func(line []byte, pos int) {
					got = append(got, strconv.Itoa(pos)+":"+string(line))
				})
				if src.err != nil {
					t.Fatal(src.err)
				}
				if strings.Join(got, "|") != strings.Join(want, "|") {
					t.Fatalf("[%d,%d) by %d:\n got  %q\n want %q", off, end, n, got, want)
				}
			}
		}
	}
}

// orUnsure is fn's answer, or "unsure" when it bails out to Node.
func orUnsure(fn func() string) (s string) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(unsureT); !ok {
				panic(r)
			}
			s = "unsure"
		}
	}()
	return fn()
}

func pageJSON(tr *Transcript, want int) string {
	page, err := tr.ReadBefore(-1, want)
	if err != nil {
		return "error: " + err.Error()
	}
	return jsonx.MarshalString(page.JS())
}
