//go:build !windows

package herdr

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func benchGit(b *testing.B, dir string, args ...string) {
	b.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		b.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// BenchmarkLandedRefresh is one GET /api/herdr/landed refresh, the desktop's
// every 20 s, over three agents' folders of a 3000-file repository: one
// landed, one with two commits ahead (worktree), one with changes
// (worktree). It reports the git runs and their CPU per refresh.
func BenchmarkLandedRefresh(b *testing.B) {
	if _, err := exec.LookPath("git"); err != nil {
		b.Skip("no git")
	}
	root, _ := filepath.EvalSymlinks(b.TempDir())
	remote, clone := filepath.Join(root, "remote.git"), filepath.Join(root, "clone")
	benchGit(b, root, "init", "-q", "--bare", "-b", "main", remote)
	benchGit(b, root, "clone", "-q", remote, clone)
	benchGit(b, clone, "checkout", "-q", "-b", "main")
	for i := 0; i < 3000; i++ {
		p := filepath.Join(clone, fmt.Sprintf("pkg%02d/sub%d/file%04d.go", i%40, i%7, i))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(strings.Repeat("package x // line\n", 20+i%50)), 0o644)
	}
	benchGit(b, clone, "add", ".")
	benchGit(b, clone, "commit", "-q", "-m", "one")
	benchGit(b, clone, "push", "-q", "-u", "origin", "main")
	benchGit(b, clone, "remote", "set-head", "origin", "main")
	ahead, dirty := filepath.Join(root, "ahead"), filepath.Join(root, "dirty")
	benchGit(b, clone, "worktree", "add", "-q", "-b", "feature", ahead, "origin/main")
	benchGit(b, clone, "worktree", "add", "-q", "-b", "wip", dirty, "origin/main")
	for i := 0; i < 2; i++ {
		os.WriteFile(filepath.Join(ahead, fmt.Sprintf("new%d.go", i)), []byte("package x\n"), 0o644)
		benchGit(b, ahead, "add", ".")
		benchGit(b, ahead, "commit", "-q", "-m", "c")
	}
	os.WriteFile(filepath.Join(dirty, "pkg00/sub0/file0000.go"), []byte("package y\n"), 0o644)
	os.WriteFile(filepath.Join(dirty, "untracked.go"), []byte("package y\n"), 0o644)
	for _, d := range []string{clone, ahead, dirty} {
		benchGit(b, d, "status", "--porcelain") // the index as an agent's git leaves it
	}
	// Refs as they stand between an agent's commits: written a while ago.
	old := time.Now().Add(-time.Hour)
	filepath.Walk(filepath.Join(clone, ".git"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && (strings.Contains(p, string(filepath.Separator)+"refs") || filepath.Base(p) == "HEAD" || filepath.Base(p) == "packed-refs") {
			os.Chtimes(p, old, old)
		}
		return nil
	})

	var spawned atomic.Int64
	var now int64
	c := &landedCache{
		nowMS: func() int64 { return now },
		run: func(ctx context.Context, args []string, cwd string) (string, error) {
			spawned.Add(1)
			return landedGit(ctx, args, cwd)
		},
	}
	panes := []paneCwd{{"p1", clone}, {"p2", ahead}, {"p3", dirty}}
	want := `{"p1":{"state":"landed","branch":"main","base":"origin/main","ahead":0,"changes":0},"p2":{"state":"ahead","branch":"feature","base":"origin/main","ahead":2,"changes":0},"p3":{"state":"dirty","branch":"wip","base":"origin/main","ahead":0,"changes":2}}`
	refresh := func() {
		now += 20_000
		if got := string(jsonx.Marshal(c.forPanes(context.Background(), panes))); got != want {
			b.Fatalf("got %s", got)
		}
	}
	refresh() // a server that has been running
	spawned.Store(0)
	start := benchChildCPU()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		refresh()
	}
	b.StopTimer()
	b.ReportMetric(float64((benchChildCPU()-start).Microseconds())/1000/float64(b.N), "childCPU-ms/op")
	b.ReportMetric(float64(spawned.Load())/float64(b.N), "spawns/op")
}

func benchChildCPU() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}
