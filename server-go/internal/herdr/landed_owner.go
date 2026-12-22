package herdr

// landed.ts's landedOwn, landedTimes and landsByContent: what GET
// /api/herdr/landed says of one chat, not only of its folder.
//
// Uncommitted changes are a folder's, and many chats can share a folder
// (a project's main checkout): every chat in it wore the folder's orange
// "not merged" mark for changes another chat, or the user, left there
// long after or before it ran. A change counts on a chat only when it was
// last written while that chat was about: from its session's start to a
// little after it last moved.
//
// A branch merged by squash or rebase whose files main has changed since
// fails merge-tree's test (mergesToNothing), and it read as not merged.
// landsByContent asks whether every line the branch added or removed is
// so in the default branch, or was there and has been changed since.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// landedPane is a pane with its folder and its chat's time, in ms since the
// epoch: since is when its session began, active when it last moved; 0
// when not known.
type landedPane struct {
	pane, cwd     string
	since, active int64
}

// landedOwnSlack is how far outside a chat's time a change may have been
// written and still be its: last_active is floored to the minute.
const landedOwnSlack = 2 * 60_000

// landedOwn is the folder's state l as the chat p has it: only the changes
// written within p's time count (times, from landedTimes; 0 for one whose
// time isn't known, which counts on every chat).
func landedOwn(l *herdrLanded, times []int64, p landedPane) *herdrLanded {
	if l == nil || l.state != "dirty" || (p.since <= 0 && p.active <= 0) || len(times) != l.changes {
		return l
	}
	own := 0
	for _, t := range times {
		if t <= 0 || ((p.since <= 0 || t >= p.since-landedOwnSlack) && (p.active <= 0 || t <= p.active+landedOwnSlack)) {
			own++
		}
	}
	if own == l.changes {
		return l
	}
	out := *l
	out.changes = own
	switch {
	case own > 0:
		out.state = "dirty"
	case l.ahead > 0:
		out.state = "ahead"
	default:
		out.state = "landed"
	}
	return &out
}

// landedMaxStat is how many changes landedTimes looks at; the rest count on
// every chat.
const landedMaxStat = 1000

// landedTimes is when each change git status --porcelain listed was last
// written (ms), from top, the work tree's top folder: a deleted file's
// folder's time. 0 when it can't tell.
func landedTimes(top string, lines []string) []int64 {
	out := make([]int64, len(lines))
	for i, l := range lines {
		if i >= landedMaxStat || len(l) < 4 {
			continue
		}
		p := l[3:]
		if l[0] == 'R' || l[0] == 'C' {
			if _, after, ok := strings.Cut(p, " -> "); ok {
				p = after
			}
		}
		p = gitUnquote(p)
		if p == "" {
			continue
		}
		at := filepath.Join(top, filepath.FromSlash(strings.TrimSuffix(p, "/")))
		for {
			if fi, err := os.Lstat(at); err == nil {
				out[i] = fi.ModTime().UnixMilli()
				break
			}
			up := filepath.Dir(at)
			if up == at || len(up) < len(top) {
				break
			}
			at = up
		}
	}
	return out
}

// gitUnquote is a path as git quotes one with unusual characters in it:
// "a\tb" and octal bytes ("\303\251").
func gitUnquote(p string) string {
	if len(p) < 2 || p[0] != '"' || p[len(p)-1] != '"' {
		return p
	}
	if s, err := strconv.Unquote(p); err == nil {
		return s
	}
	return ""
}

// landedContentMax is the most lines changed on a branch that
// landsByContent reads; a bigger branch keeps merge-tree's answer.
const landedContentMax = 50_000

// landsByContent is whether every line HEAD added or removed since it left
// base is so in base too, or was so there once (base changed it again
// after a squash or rebase). A handful of lines out of a thousand may
// differ: main took the change and reworded a line of it.
func landsByContent(ctx context.Context, run gitRun, cwd, base string) bool {
	mb, err := run(ctx, []string{"merge-base", base, "HEAD"}, cwd)
	mb = strings.TrimSpace(mb)
	if err != nil || mb == "" {
		return false
	}
	stat, err := run(ctx, []string{"diff", "--shortstat", mb, "HEAD"}, cwd)
	if err != nil || shortstatLines(stat) > landedContentMax {
		return false
	}
	diff := []string{"--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "-U0"}
	out, err := run(ctx, append(append([]string{"diff"}, diff...), mb, "HEAD"), cwd)
	if err != nil {
		return false
	}
	ours := diffLineSet(out)
	if len(ours) == 0 {
		return false
	}
	if out, err = run(ctx, append(append([]string{"diff"}, diff...), base, "HEAD"), cwd); err != nil {
		return false
	}
	missing := map[diffLine]bool{}
	paths := map[string]bool{}
	for k := range diffLineSet(out) {
		if ours[k] {
			missing[k] = true
			paths[k.path] = true
		}
	}
	if len(missing) == 0 {
		return true
	}
	if len(paths) > 200 {
		return false
	}
	args := append(append([]string{"log"}, diff...), "-p", "--format=", mb+".."+base, "--")
	for p := range paths {
		args = append(args, ":(literal)"+p)
	}
	if out, err = run(ctx, args, cwd); err != nil {
		return false
	}
	was := diffLineSet(out)
	left := 0
	for k := range missing {
		if !was[k] {
			left++
		}
	}
	return left == 0 || (left <= 3 && left*1000 <= len(ours))
}

// shortstatLines is the insertions and deletions git diff --shortstat
// counts.
func shortstatLines(s string) int {
	n := 0
	for _, part := range strings.Split(strings.TrimSpace(s), ",") {
		f := strings.Fields(part)
		if len(f) >= 2 && (strings.HasPrefix(f[1], "insertion") || strings.HasPrefix(f[1], "deletion")) {
			v, _ := strconv.Atoi(f[0])
			n += v
		}
	}
	return n
}

// diffLine is a line a diff adds (+) or removes (-) in a file, trimmed.
type diffLine struct {
	path string
	sign byte
	text string
}

// diffLineSet is the lines a -U0 patch (git diff or git log -p) adds and
// removes, leaving out those too short to tell one change from another
// (fewer than four characters besides spaces).
func diffLineSet(patch string) map[diffLine]bool {
	out := map[diffLine]bool{}
	path, minus := "", ""
	header := false
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			header, path, minus = true, "", ""
			continue
		case header && strings.HasPrefix(l, "--- "):
			minus = diffPath(l[4:], "a/")
			continue
		case header && strings.HasPrefix(l, "+++ "):
			path = diffPath(l[4:], "b/")
			if path == "" {
				path = minus
			}
			continue
		case strings.HasPrefix(l, "@@"):
			header = false
			continue
		}
		if header || path == "" || l == "" || (l[0] != '+' && l[0] != '-') {
			continue
		}
		text := strings.TrimSpace(l[1:])
		n := 0
		for _, r := range text {
			if !unicode.IsSpace(r) {
				n++
			}
		}
		if n >= 4 {
			out[diffLine{path, l[0], text}] = true
		}
	}
	return out
}

// diffPath is a ---/+++ line's path without its a/ or b/; "" for /dev/null.
func diffPath(s, prefix string) string {
	s = gitUnquote(strings.TrimRight(s, "\t"))
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}
