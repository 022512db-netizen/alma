package herdr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/fswatch"
)

// git status looks at every file of a work tree. The desktop and the phones
// ask for every agent's folder every 20 s, so a Mac with thirty agents on
// thirty worktrees looked at 300,000 files a round, about half a core while
// they asked, nearly always to hear what it heard before. Its answer can change
// only when the work tree does, or the index, or the commit HEAD is at: the
// first is watched (fswatch.Quiet), the other two are a few files' times.

const (
	// quietMaxAge is how long an answer stands before git is asked again all
	// the same, one work tree at a time (askAgain): a write the watch can't
	// see.
	quietMaxAge = time.Hour
	// quietIdle is how long the watch of a tree that changes outlives the
	// last question: each change wakes it, and git is to be asked anyway.
	quietIdle = 3 * time.Minute
	// quietKeep is how long a still tree's outlives it. That one costs
	// nothing, and saves the git status when somebody looks at Alma again.
	quietKeep = 24 * time.Hour
	// quietMax is how many work trees are watched; the rest ask git.
	quietMax = 96
)

// treeWatch is fswatch.Quiet (tests).
type treeWatch interface {
	Seq() uint64
	Close()
}

type quietTree struct {
	watch treeWatch
	asked time.Time

	kept    bool
	key     string
	seq     uint64
	at      time.Time
	changes int
	times   []int64
}

// landedQuiet keeps git status's answers by work tree while they stand.
type landedQuiet struct {
	mu    sync.Mutex
	m     map[string]*quietTree
	sweep *time.Timer
	off   bool // no watch on this system
	again askAgain

	open func(top string) (treeWatch, error) // tests
	now  func() time.Time                    // tests
}

func openQuiet(top string) (treeWatch, error) { return fswatch.WatchQuiet(top, ".git") }

func (q *landedQuiet) clock() time.Time {
	if q.now != nil {
		return q.now()
	}
	return time.Now()
}

// of is landedChanges, from the last time when nothing has changed since.
func (q *landedQuiet) of(ctx context.Context, run gitRun, cwd, top string) (int, []int64, bool) {
	key := ""
	if top != "" {
		key = statusKey(cwd, top)
	}
	if key == "" {
		return landedChanges(ctx, run, cwd, top)
	}
	now := q.clock()
	t := q.tree(top, now)
	if t == nil {
		return landedChanges(ctx, run, cwd, top)
	}
	// Noted before git looks: what changes while it does counts as after.
	seq := t.watch.Seq()
	q.mu.Lock()
	if t.kept && t.key == key && t.seq == seq && !now.Before(t.at) &&
		(now.Sub(t.at) < quietMaxAge || !q.again.turn(now.UnixMilli())) {
		n, times := t.changes, t.times
		q.mu.Unlock()
		return n, times, true
	}
	q.mu.Unlock()
	n, times, ok := landedChanges(ctx, run, cwd, top)
	q.mu.Lock()
	t.kept = ok
	t.key, t.seq, t.at, t.changes, t.times = key, seq, now, n, times
	q.mu.Unlock()
	return n, times, ok
}

// tree is top's watch, opened on the first question; nil without one.
func (q *landedQuiet) tree(top string, now time.Time) *quietTree {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.off {
		return nil
	}
	if t := q.m[top]; t != nil {
		t.asked = now
		return t
	}
	if len(q.m) >= quietMax {
		return nil
	}
	open := q.open
	if open == nil {
		open = openQuiet
	}
	w, err := open(top)
	if errors.Is(err, fswatch.ErrNotLocal) {
		return nil
	}
	if err != nil {
		q.off = len(q.m) == 0
		return nil
	}
	if q.m == nil {
		q.m = map[string]*quietTree{}
	}
	t := &quietTree{watch: w, asked: now}
	q.m[top] = t
	if q.sweep == nil {
		q.sweep = time.AfterFunc(quietIdle, q.sweepIdle)
	}
	return t
}

// sweepIdle closes the watches nobody has asked about in a while: soon where
// something changed since, after quietKeep where all is still.
func (q *landedQuiet) sweepIdle() {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.clock()
	for top, t := range q.m {
		idle := now.Sub(t.asked)
		if idle >= quietKeep || (idle >= quietIdle && (!t.kept || t.seq != t.watch.Seq())) {
			t.watch.Close()
			delete(q.m, top)
		}
	}
	if q.sweep != nil {
		q.sweep.Stop()
		q.sweep = nil
	}
	if len(q.m) > 0 {
		q.sweep = time.AfterFunc(quietIdle, q.sweepIdle)
	}
}

// statusKey is a stamp of what git status reads outside the work tree's
// files: the commit HEAD is at, the index, the ignores and settings of the
// repository and the user. "" when it can't tell: no git dir found, submodules (their
// commits live in .git), reftable refs, or one of them written within
// refsRacy.
func statusKey(cwd, top string) string {
	gitDir, common, ok := findGitDir(cwd)
	if !ok {
		return ""
	}
	if _, err := os.Lstat(filepath.Join(top, ".gitmodules")); err == nil {
		return ""
	}
	if _, err := os.Lstat(filepath.Join(common, "reftable")); err == nil {
		return ""
	}
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil || len(head) > 4096 {
		return ""
	}
	var b strings.Builder
	b.Grow(256)
	b.WriteString(gitDir)
	b.WriteByte('|')
	b.Write(head)
	now, fresh := refsNow(), false
	stat := func(p string) bool {
		fi, err := os.Lstat(p)
		if err != nil {
			b.WriteString("|-")
			return false
		}
		if now.Sub(fi.ModTime()) < refsRacy {
			fresh = true
		}
		b.WriteByte('|')
		b.WriteString(strconv.FormatInt(fi.ModTime().UnixNano(), 36))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(fi.Size(), 36))
		return true
	}
	if ref, ok := symref(head); ok {
		own := stat(filepath.Join(gitDir, ref))
		shared := stat(filepath.Join(common, ref))
		if !own && !shared {
			stat(filepath.Join(common, "packed-refs"))
		}
	}
	stat(filepath.Join(gitDir, "index"))
	stat(filepath.Join(common, "info", "exclude"))
	stat(filepath.Join(common, "config"))
	stat(filepath.Join(gitDir, "config.worktree"))
	for _, p := range userGitFiles() {
		stat(p)
	}
	if fresh {
		return ""
	}
	return b.String()
}

// userGitFiles are the user's git settings and the usual places of their
// ignores.
var userGitFiles = sync.OnceValue(func() []string {
	var out []string
	if p := os.Getenv("GIT_CONFIG_GLOBAL"); p != "" {
		out = append(out, p)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return out
	}
	conf := os.Getenv("XDG_CONFIG_HOME")
	if conf == "" {
		conf = filepath.Join(home, ".config")
	}
	return append(out,
		filepath.Join(home, ".gitconfig"), filepath.Join(home, ".gitignore"), filepath.Join(home, ".gitignore_global"),
		filepath.Join(conf, "git", "config"), filepath.Join(conf, "git", "ignore"))
})
