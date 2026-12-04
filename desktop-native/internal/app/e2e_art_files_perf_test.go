//go:build e2e

package app

// The file browser stays smooth in a big workspace (Discord: W.Y., "切换文件
// 和滚动文件一秒才跳一下"): scrolling a long file, switching files, and a
// tree that the watcher resends while files change keep every frame short.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/pprof"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestE2EArtFilesPerf(t *testing.T) {
	e := artE2ESetup(t, false)
	a, tt := e.a, e.tt
	s := a.artS()
	// A workspace the size of a real project: 40 folders of 100 files.
	for d := 0; d < 40; d++ {
		dir := filepath.Join(e.ws, "pkg", fmt.Sprintf("mod%02d", d))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for f := 0; f < 100; f++ {
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%03d.go", f)), []byte("package x\n"), 0o644)
		}
	}
	var b strings.Builder
	b.WriteString("package big\n\nimport \"fmt\"\n\n")
	for i := 0; b.Len() < 400<<10; i++ {
		fmt.Fprintf(&b, "// f%d adds %q to the total, as the long comment says.\nfunc f%d(x int) int {\n\tif x > %d {\n\t\treturn x - %d // trimmed\n\t}\n\tfmt.Println(\"value\", x, %d)\n\treturn x + %d\n}\n\n", i, "n", i, i, i, i, i)
	}
	big := b.String()
	for _, n := range []string{"big1.go", "big2.go"} {
		if err := os.WriteFile(filepath.Join(e.ws, n), []byte(big), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	e.wait(t, "workspace bound", func() bool { return a.artReady() })
	x, y := artRailButtonAt(0)
	tt.ClickAt(x, y)
	tt.Move(300, 500)
	e.idle(800 * time.Millisecond)
	e.wait(t, "tree", func() bool { return s.files.loaded && artFindNode(s.files.tree, "big2.go") != nil })
	// Open every folder: the longest the tree gets.
	for _, n := range s.files.tree {
		if n.Type == "directory" {
			s.files.expanded[n.Path] = true
			for _, c := range n.Children {
				s.files.expanded[c.Path] = true
			}
		}
	}

	frame := func() time.Duration {
		st := time.Now()
		e.drain()
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		return time.Since(st)
	}
	report := func(what string, ds []time.Duration) time.Duration {
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		var sum time.Duration
		for _, d := range ds {
			sum += d
		}
		mx := ds[len(ds)-1]
		t.Logf("%s: %d frames, mean %v, p90 %v, max %v", what, len(ds), sum/time.Duration(len(ds)),
			ds[len(ds)*9/10], mx)
		return mx
	}

	open := func(name string) time.Duration {
		st := time.Now()
		a.artSelectFile(s, name)
		e.wait(t, name, func() bool {
			v := &s.files.view
			return v.path == name && v.content != nil && !v.loading
		})
		return time.Since(st)
	}
	t.Logf("open big1.go: %v", open("big1.go"))
	e.idle(500 * time.Millisecond)

	// Scroll the file: 120 wheel notches.
	var ds []time.Duration
	dir := float32(-120)
	for i := 0; i < 120; i++ {
		tt.Wheel(1150, 450, 0, dir)
		ds = append(ds, frame())
		if i == 4 && s.files.codeScroll.Y == 0 {
			dir = -dir
		}
	}
	report("scroll file", ds)
	t.Logf("file scrolled to %.0f", s.files.codeScroll.Y)
	shot(t, tt, "art-perf-scroll")

	// Scroll the tree.
	ds = ds[:0]
	for i := 0; i < 120; i++ {
		tt.Wheel(900, 450, 0, dir)
		ds = append(ds, frame())
	}
	report("scroll tree", ds)
	t.Logf("tree scrolled to %.0f, %d top-level nodes", s.files.scroll.Y, len(s.files.tree))

	// Switch back and forth.
	var sw []time.Duration
	for i := 0; i < 6; i++ {
		n := "big2.go"
		if i%2 == 1 {
			n = "big1.go"
		}
		sw = append(sw, open(n))
	}
	report("switch file (to shown)", sw)

	// A long Markdown document, as the preview shows it.
	var md strings.Builder
	sections := 0
	for i := 0; md.Len() < 200<<10; i++ {
		sections = i + 1
		fmt.Fprintf(&md, "## Section %d\n\nSome **bold** text, a [link](https://example.com/%d), and `code` in a paragraph long enough to wrap across the preview's width once or twice.\n\n- item one\n- item two with *emphasis*\n\n```go\nfunc f%d() int { return %d }\n```\n\n| a | b |\n|---|---|\n| %d | x |\n\n", i, i, i, i, i)
	}
	if err := os.WriteFile(filepath.Join(e.ws, "long.md"), []byte(md.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	e.wait(t, "long.md in tree", func() bool { return artFindNode(s.files.tree, "long.md") != nil })
	t.Logf("open long.md: %v", open("long.md"))
	e.idle(500 * time.Millisecond)
	ds = ds[:0]
	if pf := os.Getenv("ART_PERF_PROF"); pf != "" {
		if f, err := os.Create(pf); err == nil {
			_ = pprof.StartCPUProfile(f)
			defer f.Close()
		}
	}
	for i := 0; i < 30; i++ {
		tt.Wheel(1150, 450, 0, dir)
		ds = append(ds, frame())
	}
	pprof.StopCPUProfile()
	report("scroll markdown", ds)
	t.Logf("markdown scrolled to %.0f", s.files.mdScroll.Y)
	shot(t, tt, "art-perf-md")
	// Only the blocks near what shows are built (markdown/lazy.go): after
	// a jump far down, and at the very end, the headings there are drawn
	// where the preview shows, not blank room.
	inView := func() []int {
		var in []int
		v := s.files.mdVis
		for k := 0; k < sections; k++ {
			for _, r := range tt.FindAll(fmt.Sprintf("Section %d", k)) {
				if r.Y+r.H > v.Y && r.Y < v.Y+v.H {
					in = append(in, k)
				}
			}
		}
		return in
	}
	if in := inView(); len(in) == 0 {
		t.Errorf("no heading in view at %.0f", s.files.mdScroll.Y)
	}
	tt.Wheel(1150, 450, 0, dir*150)
	frame()
	mid := inView()
	t.Logf("jumped to %.0f: sections %v in view", s.files.mdScroll.Y, mid)
	if len(mid) == 0 || mid[0] < 20 {
		t.Errorf("after a jump to %.0f: sections %v in view", s.files.mdScroll.Y, mid)
	}
	shot(t, tt, "art-perf-md-mid")
	for i := 0; i < 40; i++ {
		tt.Wheel(1150, 450, 0, dir*150)
		frame()
	}
	endIn := inView()
	t.Logf("at the end %.0f: sections %v in view", s.files.mdScroll.Y, endIn)
	if len(endIn) == 0 || endIn[len(endIn)-1] != sections-1 {
		t.Errorf("at the end: sections %v in view, want through %d", endIn, sections-1)
	}
	shot(t, tt, "art-perf-md-end")
	for i := 0; i < 40; i++ {
		tt.Wheel(1150, 450, 0, -dir*150)
		frame()
	}
	if in := inView(); len(in) == 0 || in[0] != 0 {
		t.Errorf("back at the top: sections %v in view", in)
	}
	ds = ds[:0]
	for i := 0; i < 4; i++ {
		n := "big1.go"
		if i%2 == 1 {
			n = "long.md"
		}
		ds = append(ds, open(n))
	}
	report("switch code <-> markdown (to shown)", ds)

	// Files changing under the tree: the watcher resends it about once a
	// second; scroll through it.
	stop := make(chan struct{})
	go func() {
		tk := time.NewTicker(1200 * time.Millisecond)
		defer tk.Stop()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-tk.C:
				_ = os.WriteFile(filepath.Join(e.ws, "build.log"), []byte(strings.Repeat("x", i+1)), 0o644)
			}
		}
	}()
	ds = ds[:0]
	end := time.Now().Add(6 * time.Second)
	for time.Now().Before(end) {
		tt.Wheel(1150, 450, 0, dir/2)
		ds = append(ds, frame())
		time.Sleep(4 * time.Millisecond)
	}
	close(stop)
	report("scroll while the tree resyncs", ds)
}

// TestE2EHdArtFilesPerf: the same in a herdr chat's dock (W.Y. works in
// herdr), its folder given as the pane reports it (unresolved symlinks), the
// agent working: the dock neither binds again, reloads the tree nor reloads
// the open file on its own, and frames stay short.
func TestE2EHdArtFilesPerf(t *testing.T) {
	if os.Getenv("ALMA_E2E_URL") == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	repo := artSeedRepo(t) // /var/folders/…: /private/var underneath
	var b strings.Builder
	for i := 0; b.Len() < 400<<10; i++ {
		fmt.Fprintf(&b, "export function f%d(x: number): number {\n  // step %d\n  return x + %d;\n}\n\n", i, i, i)
	}
	if err := os.WriteFile(filepath.Join(repo, "big.ts"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cwd := map[string]string{"p2": repo}
	hdcE2EFixture = func(fx *hdcFixture) {
		hdArtChat(fx, "p2", repo, "main", []any{
			map[string]any{"id": "u1", "kind": "user", "text": "Look at big.ts", "time": "2026-11-28T09:00:00Z"},
			hdArtTool("t1", "Write", map[string]any{"file_path": filepath.Join(repo, "notes.md"), "content": "x\n"}),
			map[string]any{"id": "a1", "kind": "assistant", "text": "Done.", "time": "2026-11-28T09:01:00Z"},
		})
	}
	hdcE2ESnapshot = func(s string) string { return hdArtSnapshot(s, cwd) }
	push := make(chan string, 4)
	hdcE2ESnapPush, hdcE2EDock = push, true
	t.Cleanup(func() { hdcE2EFixture, hdcE2ESnapshot, hdcE2ESnapPush, hdcE2EDock = nil, nil, nil, false })

	e := hdcE2ESetup(t, false)
	a, tt := e.a, e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "transcript", func() bool { return tt.HasText("Look at big.ts") })
	e.until(t, "rail", func() bool { return tt.HasText("Changes") })
	if err := tt.Click("Files"); err != nil {
		t.Fatal(err)
	}
	s := a.artS()
	e.until(t, "workspace", func() bool { return s.open && !s.binding && s.wsID != "" })
	a.artSetTab(artTabFiles)
	e.until(t, "tree", func() bool { return s.files.loaded && artFindNode(s.files.tree, "big.ts") != nil })
	a.artSelectFile(s, "big.ts")
	e.until(t, "big.ts", func() bool { v := &s.files.view; return v.content != nil && !v.loading })
	t.Logf("bound %s at %s (pane %s)", s.wsID, s.hdCwd, repo)

	binds, trees, views, ws := s.bindSeq, s.files.treeSeq, s.files.view.seq, s.wsID
	if pf := os.Getenv("HD_PERF_PROF"); pf != "" {
		if f, err := os.Create(pf); err == nil {
			_ = pprof.StartCPUProfile(f)
			defer f.Close()
			defer pprof.StopCPUProfile()
		}
	}
	var ds []time.Duration
	dir := float32(-120)
	end := time.Now().Add(6 * time.Second)
	for i := 0; time.Now().Before(end); i++ {
		if i%3 == 0 {
			tt.Wheel(1150, 450, 0, dir)
		}
		st := time.Now()
	drain:
		for {
			select {
			case fn := <-e.p.ch:
				fs := time.Now()
				fn()
				if d := time.Since(fs); d > 20*time.Millisecond {
					t.Logf("posted %s took %v", runtime.FuncForPC(reflect.ValueOf(fn).Pointer()).Name(), d.Round(time.Millisecond))
				}
			default:
				break drain
			}
		}
		as := time.Now()
		tt.Advance(16 * time.Millisecond)
		if d := time.Since(as); d > 20*time.Millisecond {
			t.Logf("advance took %v", d.Round(time.Millisecond))
		}
		fs := time.Now()
		tt.Frame()
		if d := time.Since(fs); d > 20*time.Millisecond {
			t.Logf("frame took %v", d.Round(time.Millisecond))
		}
		ds = append(ds, time.Since(st))
		if d := time.Since(st); d > 30*time.Millisecond {
			t.Logf("slow frame at %v: %v", time.Since(end.Add(-6*time.Second)).Round(time.Millisecond), d.Round(time.Millisecond))
		}
		if i == 15 && s.files.codeScroll.Y == 0 {
			dir = -dir
		}
		time.Sleep(10 * time.Millisecond)
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	var sum time.Duration
	for _, d := range ds {
		sum += d
	}
	t.Logf("herdr dock: %d frames, mean %v, p90 %v, max %v; scrolled to %.0f", len(ds), sum/time.Duration(len(ds)), ds[len(ds)*9/10], ds[len(ds)-1], s.files.codeScroll.Y)
	t.Logf("in 6s: binds +%d, tree loads +%d, file loads +%d, workspace %s -> %s", s.bindSeq-binds, s.files.treeSeq-trees, s.files.view.seq-views, ws, s.wsID)
	if s.bindSeq != binds || s.files.view.seq != views {
		t.Errorf("the dock bound again (%d) or reloaded the open file (%d) on its own", s.bindSeq-binds, s.files.view.seq-views)
	}
	shot(t, tt, "hd-art-perf")
}
