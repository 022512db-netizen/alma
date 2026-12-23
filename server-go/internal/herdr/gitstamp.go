package herdr

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What a folder's branch, base and commits ahead are (GET /api/herdr/landed
// and /api/herdr/prs) changes only when its refs do: HEAD, the branch it
// names, origin/HEAD and the base, packed-refs. The desktop asks for every
// agent's folder every 20 s, and each asked git four to six times, a few
// hundred git runs a minute with fifty agents open. gitRefsStamp reads those
// files' sizes and times, so a folder whose refs stand as they were runs only
// git status (whether it has changes, which no ref tells).

// refsMaxAge is how long an answer kept by refs stands before git is asked
// again all the same, one folder at a time (askAgain). It was five minutes:
// whoever came back to Alma after that had git asked about every folder at
// once.
const refsMaxAge = 60 * 60_000 // ms

// askAgain says when an answer that stands may be asked for again only
// because it is old: one a minute, so that many of one age don't all go at
// once. Until its turn comes the old answer is served.
type askAgain struct {
	last int64
	any  bool
}

const askAgainEvery = 60_000 // ms

func (a *askAgain) turn(now int64) bool {
	if a.any && now >= a.last && now-a.last < askAgainEvery {
		return false
	}
	a.last, a.any = now, true
	return true
}

// refsRacy is how recent a ref file's change may be and still be trusted: a
// file system that keeps times to the second (HFS+) shows two writes in one
// second as one.
const refsRacy = 2 * time.Second

// refsNow is the time ref files' changes are measured against (tests).
var refsNow = time.Now

// gitRefsStamp is the repository holding cwd (its git dir) and a stamp of
// the ref files landedOf and branchOf read. ok is false when it can't tell:
// no repository found, GIT_DIR and the like set, reftable refs, or a ref
// changed within refsRacy.
func gitRefsStamp(cwd string, now time.Time) (gitDir, stamp string, ok bool) {
	gitDir, common, ok := findGitDir(cwd)
	if !ok {
		return "", "", false
	}
	if _, err := os.Lstat(filepath.Join(common, "reftable")); err == nil {
		return "", "", false
	}
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil || len(head) > 4096 {
		return "", "", false
	}
	var b strings.Builder
	b.Grow(512)
	fresh := false
	stat := func(p string) {
		fi, err := os.Lstat(p)
		if err != nil {
			b.WriteString("-|")
			return
		}
		mt := fi.ModTime()
		if now.Sub(mt) < refsRacy {
			fresh = true
		}
		b.WriteString(strconv.FormatInt(mt.UnixNano(), 36))
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(fi.Size(), 36))
		b.WriteByte('|')
	}
	b.Write(head)
	b.WriteByte('|')
	stat(filepath.Join(gitDir, "HEAD"))
	if ref, ok := symref(head); ok {
		stat(filepath.Join(gitDir, ref))
		stat(filepath.Join(common, ref))
	}
	originHead := filepath.Join(common, "refs", "remotes", "origin", "HEAD")
	stat(originHead)
	if oh, err := os.ReadFile(originHead); err == nil && len(oh) <= 4096 {
		b.Write(oh)
		b.WriteByte('|')
		if ref, ok := symref(oh); ok {
			stat(filepath.Join(common, ref))
		}
	}
	for _, p := range []string{
		"refs/remotes/origin/main", "refs/remotes/origin/master", "packed-refs",
		"refs/tags", "refs/replace", "shallow", "info/grafts",
	} {
		stat(filepath.Join(common, filepath.FromSlash(p)))
	}
	if fresh {
		return "", "", false
	}
	return gitDir, b.String(), true
}

// symref is a "ref: refs/heads/x" file's ref, as a path.
func symref(b []byte) (string, bool) {
	s := strings.TrimSpace(string(b))
	ref, ok := strings.CutPrefix(s, "ref: ")
	if !ok || !strings.HasPrefix(ref, "refs/") || strings.Contains(ref, "..") {
		return "", false
	}
	return filepath.FromSlash(ref), true
}

// findGitDir is git's search for a repository from cwd up: the git dir of
// the first .git (a folder, or a file naming one, as a worktree's), and the
// common dir its refs live in. Whether git agrees is checked once by
// gitDirIs.
func findGitDir(cwd string) (gitDir, common string, ok bool) {
	for _, v := range []string{"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_CEILING_DIRECTORIES"} {
		if os.Getenv(v) != "" {
			return "", "", false
		}
	}
	if !filepath.IsAbs(cwd) {
		return "", "", false
	}
	for dir := filepath.Clean(cwd); ; {
		p := filepath.Join(dir, ".git")
		fi, err := os.Stat(p)
		switch {
		case err == nil && fi.IsDir():
			gitDir = p
		case err == nil && fi.Mode().IsRegular() && fi.Size() <= 4096:
			b, err := os.ReadFile(p)
			if err != nil {
				return "", "", false
			}
			g, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir: ")
			if !ok || g == "" {
				return "", "", false
			}
			g = filepath.FromSlash(g)
			if !filepath.IsAbs(g) {
				g = filepath.Join(dir, g)
			}
			gitDir = filepath.Clean(g)
		case err == nil || !os.IsNotExist(err):
			return "", "", false
		default:
			parent := filepath.Dir(dir)
			if parent == dir {
				return "", "", false
			}
			dir = parent
			continue
		}
		common = gitDir
		if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil && len(b) <= 4096 {
			c := filepath.FromSlash(strings.TrimSpace(string(b)))
			if !filepath.IsAbs(c) {
				c = filepath.Join(gitDir, c)
			}
			common = filepath.Clean(c)
		}
		return gitDir, common, true
	}
}

// gitDirIs reports whether git's `rev-parse --absolute-git-dir` output names
// gitDir.
func gitDirIs(out, gitDir string) bool {
	got := filepath.Clean(filepath.FromSlash(strings.TrimSpace(out)))
	if got == "." || got == "" {
		return false
	}
	if r, err := filepath.EvalSymlinks(got); err == nil {
		got = r
	}
	want := gitDir
	if r, err := filepath.EvalSymlinks(want); err == nil {
		want = r
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(got, want)
	}
	return got == want
}

// refsMemo keeps, by folder, a value read from git refs, while the folder's
// gitRefsStamp stays as it was (and refsMaxAge).
type refsMemo[T any] struct {
	mu    sync.Mutex
	m     map[string]refsKept[T]
	again askAgain
}

type refsKept[T any] struct {
	gitDir, stamp string
	at            int64 // when git was asked for all of v
	v             T
}

// refsFound is what refsMemo knows of a folder.
type refsFound int

const (
	refsNone  refsFound = iota // nothing, or it's time to ask git again
	refsMoved                  // the value from before a ref file changed
	refsStand                  // the value, still so
)

const maxRefsMemo = 256

// get is what was kept for cwd, and whether its refs still read stamp.
func (r *refsMemo[T]) get(cwd, gitDir, stamp string, now int64) (T, refsFound) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, ok := r.m[cwd]
	if !ok || k.gitDir != gitDir || now < k.at || (now-k.at >= refsMaxAge && r.again.turn(now)) {
		var zero T
		return zero, refsNone
	}
	if k.stamp != stamp {
		return k.v, refsMoved
	}
	return k.v, refsStand
}

// move is put for a value worked out from the one kept before its refs moved.
func (r *refsMemo[T]) move(cwd, gitDir, stamp string, v T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if k, ok := r.m[cwd]; ok && k.gitDir == gitDir {
		k.stamp, k.v = stamp, v
		r.m[cwd] = k
	}
}

// verified reports whether git has named gitDir as cwd's before.
func (r *refsMemo[T]) verified(cwd, gitDir string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	k, ok := r.m[cwd]
	return ok && k.gitDir == gitDir
}

func (r *refsMemo[T]) put(cwd, gitDir, stamp string, now int64, v T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[string]refsKept[T]{}
	}
	if _, ok := r.m[cwd]; !ok && len(r.m) >= maxRefsMemo {
		for k, e := range r.m {
			if now-e.at >= refsMaxAge || now < e.at {
				delete(r.m, k)
			}
		}
		for len(r.m) >= maxRefsMemo {
			var oldest string
			var oldestAt int64
			first := true
			for k, e := range r.m {
				if first || e.at < oldestAt {
					oldest, oldestAt, first = k, e.at, false
				}
			}
			delete(r.m, oldest)
		}
	}
	r.m[cwd] = refsKept[T]{gitDir: gitDir, stamp: stamp, at: now, v: v}
}

func (r *refsMemo[T]) forget(cwd string) {
	r.mu.Lock()
	delete(r.m, cwd)
	r.mu.Unlock()
}
