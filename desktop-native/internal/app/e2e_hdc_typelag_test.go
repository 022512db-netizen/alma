//go:build e2e

package app

// Typing in the composer of a long agent chat costs what it costs in a
// short one: a keystroke rebuilt every turn of the chat's window, 60–75 ms
// a key at 150 turns, on this computer's pane and another computer's alike
// (X: @9Xiaorun80689, 2026-12-06). The chat stands in for what is far out
// of sight (hdc_cull.go).

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// hdcTypeLagReply is an agent's reply as Claude Code writes them: prose
// naming the files it touched, in code and as links.
func hdcTypeLagReply(i int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Turn %d is done. I changed `internal/app/hdc_composer.go:%d` and `internal/app/hdc_items.go:%d`, "+
		"and read `src/lib/threadStateLedger.ts` and `docs/missing%d.md` on the way.\n\n", i, 100+i, 200+i, i)
	for k := 0; k < 6; k++ {
		fmt.Fprintf(&b, "- `pkg/part%d/file%d.go` keeps the cache in [file%d.go](pkg/part%d/file%d.go#L%d); see `/tmp/out-%d-%d/report.txt` too.\n", k, i, i, k, i, 10+k, i, k)
	}
	b.WriteString("\nThe tests pass: `go test ./internal/app` is green, and `scripts/e2e.sh` too.\n")
	return b.String()
}

func hdcTypeLagItems(from, n int) []any {
	var items []any
	for i := from; i < from+n; i++ {
		at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		id := fmt.Sprint(i)
		items = append(items,
			map[string]any{"id": "u" + id, "kind": "user", "text": hdcLongTurn(i), "time": at},
			map[string]any{"id": "a" + id, "kind": "assistant", "text": hdcTypeLagReply(i), "time": at},
		)
	}
	return items
}

func TestE2EHdcTypeLag(t *testing.T) {
	turns := 150
	if n, err := strconv.Atoi(os.Getenv("HDC_TYPELAG_TURNS")); err == nil {
		turns = n
	}
	ph, kp := &hdcPhases{}, &hdcPhases{}
	log.SetOutput(io.MultiWriter(ph, hdcPassFrames{kp}))
	t.Cleanup(func() { log.SetOutput(&bytes.Buffer{}) })

	m := hdcMoSetup(t)
	m.tt.SetScale(1)
	m.tt.SetSize(960, 720)
	// The pane's folder is here, with some of the files the replies name.
	cwd := t.TempDir()
	for _, f := range []string{"internal/app/hdc_composer.go", "internal/app/hdc_items.go", "src/lib/threadStateLedger.ts"} {
		p := filepath.Join(cwd, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	sel := hdcTestSelect(m.a)
	sel.Pane.Cwd = cwd

	m.p.until(t, "the fixture", 20*time.Second, m.tt, func() bool { return len(m.state().Items) > 0 })
	feed := func(from, to int) {
		go func() {
			for k := from; k < to; k += 50 {
				m.feed <- map[string]any{"type": "items", "items": hdcTypeLagItems(k, min(50, to-k))}
			}
		}()
		m.p.until(t, "the session", 60*time.Second, m.tt, func() bool { return len(m.state().Items) >= to*2 })
		hdcFrames(m, ph, 10)
	}

	r, ok := m.tt.Find("Attach files") // the textarea is above the toolbar
	if !ok {
		t.Fatal("no composer")
	}
	m.tt.ClickAt(r.X+200, r.Y-25)
	m.idle(200 * time.Millisecond)

	// Each keystroke is a frame; the frames run 16ms of the clock apart and
	// as much real time apart as a typist leaves, so what the chat keeps
	// for a few seconds goes stale while they type. app is the mean of the
	// n heaviest keystroke frames' own part, without the software
	// rasterizer's.
	typeOnce := func(label string, n int, prof string) (app float64) {
		ph.take()
		kp.take()
		if prof != "" {
			f, err := os.Create(prof)
			if err == nil {
				pprof.StartCPUProfile(f)
				defer func() { pprof.StopCPUProfile(); f.Close() }()
			}
		}
		var total time.Duration
		for i := 0; i < n; i++ {
			start := time.Now()
			m.tt.Type(string(rune('a' + i%26)))
			m.drain()
			m.tt.Advance(16 * time.Millisecond)
			m.tt.Frame()
			total += time.Since(start)
			time.Sleep(60 * time.Millisecond)
		}
		a := ph.take()
		if k := kp.take(); len(k) > 0 {
			a = k // the keystrokes' own frames: an edit builds twice
		}
		if len(a) == 0 {
			t.Skip("no frame log: run with MYGO_FRAME_STATS=all")
		}
		sort.Sort(sort.Reverse(sort.Float64Slice(a)))
		top := a[:min(n, len(a))]
		for _, v := range top {
			app += v
		}
		app /= float64(len(top))
		t.Logf("%s: %d keystrokes, %.2f ms each; app part of the keystrokes' frames %.2f ms (the heaviest %.2f ms)",
			label, n, (total/time.Duration(n)).Seconds()*1000, app, a[0])
		return app
	}

	const keys = 40
	short := 10
	feed(0, short)
	sel.Remote = false
	base := typeOnce(fmt.Sprintf("%d turns, this computer's pane", short), keys, "")
	feed(short, max(turns, short))
	sel.Remote = true
	hdcFrames(m, ph, 10) // the pane read anew, not a keystroke
	remote := typeOnce(fmt.Sprintf("%d turns, another computer's pane", turns), keys, "")
	sel.Remote = false
	hdcFrames(m, ph, 10)
	local := typeOnce(fmt.Sprintf("%d turns, this computer's pane", turns), keys, os.Getenv("HDC_TYPELAG_PROF"))

	for _, v := range []float64{remote, local} {
		if v > 2*base+3 {
			t.Errorf("a keystroke at %d turns: app part %.2f ms, at %d turns %.2f ms", turns, v, short, base)
		}
	}
}

// hdcPassFrames passes on the frames built in more than one pass: an
// edit's, which builds again to show its outcome.
type hdcPassFrames struct{ h *hdcPhases }

func (w hdcPassFrames) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte(" passes)")) {
		w.h.Write(b)
	}
	return len(b), nil
}
