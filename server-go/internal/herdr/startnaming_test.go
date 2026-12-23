//go:build darwin || linux

package herdr

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/gctune"
	"github.com/yetone/alma/server-go/internal/herdrtranscript"
)

// askDepths is how far from the end (MB) the user's last ask stands in the
// sessions of a busy Mac's agent panes, by quantile: what naming a pane's
// turn has to read back over.
var askDepths = map[string][][2]float64{
	herdrtranscript.Claude: {{0, .01}, {.25, .04}, {.5, .07}, {.75, .2}, {.9, 1.6}, {.95, 2.6}, {.99, 7}, {1, 19}},
	herdrtranscript.Pi:     {{0, .02}, {.25, .08}, {.5, .8}, {.75, 3.6}, {.9, 12.4}, {.95, 19}, {.99, 44}, {1, 44}},
}

func askDepth(kind string, q float64) int64 {
	d := askDepths[kind]
	for i := 1; i < len(d); i++ {
		if q <= d[i][0] {
			f := (q - d[i-1][0]) / (d[i][0] - d[i-1][0])
			return int64((d[i-1][1] + f*(d[i][1]-d[i-1][1])) * 1e6)
		}
	}
	return int64(d[len(d)-1][1] * 1e6)
}

// synthPane writes a session whose last ask stands about depth bytes from
// its end, 3 MB of earlier turns before it.
func synthPane(tb testing.TB, file, kind string, depth, seed int64) {
	tb.Helper()
	f, err := os.Create(file)
	if err != nil {
		tb.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	r := rand.New(rand.NewSource(seed))
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	line := 0
	var n int64
	put := func(s string) {
		w.WriteString(s + "\n")
		n += int64(len(s)) + 1
		line++
		at = at.Add(3 * time.Second)
	}
	prose := func(n int) string { return strings.Repeat(`ok pkg/x 0.21s\n`, n/16+1) }
	stamp := func() string { return at.Format("2006-01-02T15:04:05.000Z") }
	claude := func(typ, message string) {
		put(fmt.Sprintf(`{"parentUuid":"u%d","isSidechain":false,"cwd":"/work/repo","sessionId":"synthetic","type":"%s","uuid":"u%d","timestamp":"%s","message":%s}`, line-1, typ, line, stamp(), message))
	}
	pi := func(message string) {
		put(fmt.Sprintf(`{"type":"message","id":"e%d","parentId":"e%d","timestamp":"%s","message":%s}`, line, line-1, stamp(), message))
	}
	ask := func(text string) {
		if kind == herdrtranscript.Claude {
			claude("user", fmt.Sprintf(`{"role":"user","content":"%s"}`, text))
		} else {
			pi(fmt.Sprintf(`{"role":"user","content":[{"type":"text","text":"%s"}]}`, text))
		}
	}
	step := func(k int) {
		id := fmt.Sprintf("call_%d", line)
		size := 500 + r.Intn(9000)
		if k%20 == 19 {
			size = 60_000 + r.Intn(150_000)
		}
		if kind == herdrtranscript.Claude {
			claude("assistant", fmt.Sprintf(`{"role":"assistant","content":[{"type":"tool_use","id":"%s","name":"Bash","input":{"command":"%s"}}]}`, id, prose(200)))
			claude("user", fmt.Sprintf(`{"role":"user","content":[{"tool_use_id":"%s","type":"tool_result","content":"%s"}]}`, id, prose(size)))
			if k%4 == 0 {
				claude("assistant", fmt.Sprintf(`{"role":"assistant","content":[{"type":"text","text":"%s"}]}`, prose(400)))
			}
			return
		}
		pi(fmt.Sprintf(`{"role":"assistant","content":[{"type":"text","text":"%s"},{"type":"toolCall","id":"%s","name":"bash","arguments":{"command":"%s"}}]}`, prose(100), id, prose(200)))
		pi(fmt.Sprintf(`{"role":"toolResult","toolCallId":"%s","toolName":"bash","content":[{"type":"text","text":"%s"}],"isError":false}`, id, prose(size)))
	}
	if kind == herdrtranscript.Pi {
		put(`{"type":"session","version":3,"id":"synthetic","timestamp":"2026-12-01T00:00:00.000Z","cwd":"/work/repo"}`)
	}
	for k := 0; n < 3<<20; k++ {
		if k%30 == 0 {
			ask(fmt.Sprintf("look into the login page, part %d", k))
		}
		step(k)
	}
	ask(fmt.Sprintf("make the settings page open faster, case %d", seed))
	from := n
	for k := 0; n-from < depth; k++ {
		step(k)
	}
	if err := w.Flush(); err != nil {
		tb.Fatal(err)
	}
}

// panesOf are the agent panes of a busy Mac under dir, written once: the
// snapshot that names them, and each pane's session.
func panesOf(t *testing.T, dir string) (snapshot any, files map[string]sweepFile) {
	t.Helper()
	files = map[string]sweepFile{}
	var list []any
	for _, k := range []struct {
		kind string
		n    int
	}{{herdrtranscript.Claude, 321}, {herdrtranscript.Pi, 141}} {
		for i := range k.n {
			id := fmt.Sprintf("%s-%d", k.kind, i)
			p := filepath.Join(dir, "pane-"+id+".jsonl")
			if _, err := os.Stat(p); err != nil {
				synthPane(t, p+".part", k.kind, askDepth(k.kind, float64(i)/float64(k.n-1)), int64(i))
				if err := os.Rename(p+".part", p); err != nil {
					t.Fatal(err)
				}
			}
			files[id] = sweepFile{k.kind, p}
			list = append(list, obj("pane_id", id, "agent", k.kind, "agent_status", "idle", "agent_session", obj("kind", "id", "value", "s-"+id)))
		}
	}
	return obj("panes", list), files
}

// nameAll names every pane of snapshot as the first snapshot after a start
// does, and returns once each has its title.
func nameAll(t *testing.T, snapshot any, files map[string]sweepFile, kept *TurnKeep) *PaneTurnTitles {
	t.Helper()
	turns := &PaneTurnTitles{}
	var wg sync.WaitGroup
	wg.Add(len(files))
	n := NewTurnNamer(TurnNamerOptions{
		Titles: NewTurnTitles(TurnTitlesOptions{
			Summarize: func(_ string, done func(string, error)) { go done("Faster settings page", nil) },
			Warn:      t.Logf,
		}),
		Transcript: func(id string) (TurnTailReader, string, bool, error) {
			f := files[id]
			return &herdrtranscript.Transcript{Path: f.path, Format: f.kind}, "s-" + id, true, nil
		},
		PaneTurns:  turns,
		Redecorate: wg.Done,
		Warn:       t.Logf,
		Kept:       kept,
	})
	n.NameNewPanes(snapshot)
	wg.Wait()
	return turns
}

// TestStartNamingCost is the naming of every agent pane at a start:
// HERDR_NAMING_DIR=<folder for the sessions>; HERDR_NAMING_KEPT=<file> for
// one that keeps the turns there, so the next run is the start after it.
func TestStartNamingCost(t *testing.T) {
	dir := os.Getenv("HERDR_NAMING_DIR")
	if dir == "" {
		t.Skip("HERDR_NAMING_DIR not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	snapshot, files := panesOf(t, dir)
	if os.Getenv("HERDR_SWEEP_PREPARE") != "" {
		return
	}
	gctune.Start()
	if p := os.Getenv("HERDR_SWEEP_PROFILE"); p != "" {
		f, _ := os.Create(p + ".cpu")
		pprof.StartCPUProfile(f)
		defer f.Close()
		defer pprof.StopCPUProfile()
	}
	t0, c0 := time.Now(), cpuNow()
	var kept *TurnKeep
	if p := os.Getenv("HERDR_NAMING_KEPT"); p != "" {
		kept = NewTurnKeep(p, nil)
		defer kept.Save()
	}
	nameAll(t, snapshot, files, kept)
	cpu, wall := cpuNow()-c0, time.Since(t0)
	foot := footprintNow()
	time.Sleep(6 * time.Second)
	t.Logf("named %d panes: cpu %.2f s, wall %.2f s; at the end %s; settled %s", len(files), cpu.Seconds(), wall.Seconds(), foot, footprintNow())
}
