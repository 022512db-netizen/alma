//go:build darwin || linux

package herdr

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/gctune"
	"github.com/yetone/alma/server-go/internal/herdrtranscript"
)

// sweepSizes are the session files (MB) of a busy Mac's chats at a start,
// the biggest cut to 1 GB: what the first round of /api/herdr/ongoing reads.
var sweepSizes = map[string][]int{
	herdrtranscript.Claude: {1024, 1024, 1024, 1024, 909, 821, 515, 413, 69, 54, 37, 34, 31, 30, 28, 24, 23, 22, 22, 20, 17, 17, 17, 16, 16, 15, 13, 12, 11, 11, 11, 10, 10, 10, 9, 9, 9,
		8, 8, 8, 7, 7, 6, 6, 5, 5, 4, 4, 4, 3, 3, 3, 2, 2, 2, 2, 1, 1, 1, 1, 1, 1, 1, 1},
	herdrtranscript.Pi: {552, 332, 276, 161, 118, 114, 99, 75, 62, 45, 40, 39, 36, 33, 30, 28, 25, 22, 22, 20, 18, 16, 16, 14, 13, 12, 11, 10, 10, 9, 9, 9, 8, 8, 7, 7, 6, 6, 5, 5, 4, 4, 3, 3, 2, 2, 1, 1, 1, 1},
}

type sweepFile struct{ kind, path string }

// sweepFiles are the sessions of sweepSizes under dir, written once: one
// long file of each kind, the others copies of its start (clones where the
// file system has them).
func sweepFiles(t *testing.T, dir string) []sweepFile {
	t.Helper()
	var out []sweepFile
	for _, kind := range []string{herdrtranscript.Claude, herdrtranscript.Pi} {
		src := filepath.Join(dir, "src-"+kind+".jsonl")
		if _, err := os.Stat(src); err != nil {
			if kind == herdrtranscript.Claude {
				synthBusy(t, src+".part", 1025<<20, 1)
			} else {
				f, err := os.Create(src + ".part")
				if err != nil {
					t.Fatal(err)
				}
				body := transcriptBody("pi", "s-synthetic", "/work/repo", 8<<20)
				big := `{"type":"message","id":"r","parentId":"q","timestamp":"2026-12-19T00:00:00.000Z","message":{"role":"toolResult","content":[{"type":"text","text":"` + strings.Repeat("ok 12 passed; ", 20_000) + `"}]}}` + "\n"
				for n := 0; n < 560<<20; n += len(body) + 8*len(big) {
					f.Write(body)
					f.WriteString(strings.Repeat(big, 8))
				}
				f.Close()
			}
			if err := os.Rename(src+".part", src); err != nil {
				t.Fatal(err)
			}
		}
		for i, mb := range sweepSizes[kind] {
			p := filepath.Join(dir, fmt.Sprintf("%s-%02d-%d.jsonl", kind, i, mb))
			if _, err := os.Stat(p); err != nil {
				if exec.Command("cp", "-c", src, p+".part").Run() == nil {
					os.Truncate(p+".part", int64(mb)<<20)
				} else {
					in, _ := os.Open(src)
					f, err := os.Create(p + ".part")
					if err != nil {
						t.Fatal(err)
					}
					io.CopyN(f, in, int64(mb)<<20)
					in.Close()
					f.Close()
				}
				if err := os.Rename(p+".part", p); err != nil {
					t.Fatal(err)
				}
			}
			out = append(out, sweepFile{kind, p})
		}
	}
	return out
}

var footLine = regexp.MustCompile(`phys_footprint(?:_peak)?: *[^\n]+`)

func footprintNow() string {
	b, _ := exec.Command("footprint", "-p", fmt.Sprint(os.Getpid())).CombinedOutput()
	return strings.Join(footLine.FindAllString(string(b), -1), ", ")
}

// TestStartSweepCost is a server's start with a busy Mac's chats: the goal
// and loop scan of every chat, asked for again every 2 s until all are
// read, while the clients open HERDR_SWEEP_CHATS chats (their messages'
// rail). HERDR_SWEEP_DIR=<folder for the sessions>, HERDR_SWEEP_SCANS=<folder
// for what they learned>: with one an earlier run left, it is a later start.
func TestStartSweepCost(t *testing.T) {
	dir := os.Getenv("HERDR_SWEEP_DIR")
	if dir == "" {
		t.Skip("HERDR_SWEEP_DIR not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := sweepFiles(t, dir)
	if os.Getenv("HERDR_SWEEP_PREPARE") != "" {
		return
	}
	herdrtranscript.KeepScansIn(os.Getenv("HERDR_SWEEP_SCANS"))
	gctune.Start()
	if p := os.Getenv("HERDR_SWEEP_PROFILE"); p != "" {
		go func() {
			time.Sleep(2 * time.Second)
			f, _ := os.Create(p + ".heap")
			pprof.Lookup("heap").WriteTo(f, 0)
			f.Close()
		}()
	}
	t0, c0 := time.Now(), cpuNow()
	scan := herdrtranscript.NewOngoingScan(func() float64 {
		return float64(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC).UnixMilli())
	})
	var wg sync.WaitGroup
	if os.Getenv("HERDR_SWEEP_CHATS") != "" {
		x := &TurnIndexes{}
		svc := &Service{}
		wg.Go(func() {
			for _, f := range files[3:6] {
				tr := &herdrtranscript.Transcript{Path: f.path, Format: f.kind}
				if _, err := x.ChatTurns(tr); err != nil {
					t.Error(err)
				}
			}
			if _, err := svc.sentIn(&herdrtranscript.Transcript{Path: files[3].path, Format: files[3].kind}); err != nil {
				t.Error(err)
			}
		})
	}
	now := float64(time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC).UnixMilli())
	for _, f := range files {
		scan.Detail(f.kind, f.path, "", now)
	}
	first := time.Since(t0)
	for _, f := range files {
		scan.OfWhole(f.kind, f.path, "")
	}
	swept := time.Since(t0)
	wg.Wait()
	cpu, wall := cpuNow()-c0, time.Since(t0)
	foot := footprintNow()
	time.Sleep(6 * time.Second)
	t.Logf("cpu %.2f s, first round %.2f s, swept %.2f s, wall %.2f s; at the end %s; settled %s", cpu.Seconds(), first.Seconds(), swept.Seconds(), wall.Seconds(), foot, footprintNow())
}
