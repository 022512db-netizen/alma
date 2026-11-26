package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The native app talks to the headless server through routes and frames
// origin's electron/ does not have yet (the IAB host, the plugin channel,
// OAuth sign-in, ...). They live in server-patches/*.patch; packaging
// applies them, in SERIES order, to a copy of the repo, builds the server
// bundle there, and checks the bundle carries each one. Nothing in the
// repo itself is written.

// x4Opts are the options of the x4_*.go files.
type x4Opts struct {
	serverPatches string // the patch dir, or "none"
	serverMJS     string // the server bundle to stage (the patched build)

	signDryRun bool // x4_sign.go: print the signing commands, sign nothing
	rpm        bool // x4_rpm.go: also make the rpm on Linux

	requireSigning   bool   // x4_sign.go: fail unless signed
	requireAnalytics bool   // gb1_posthog.go: fail without the PostHog key
	winSignFile      string // x4_sign.go: the internal sign subcommand
	winSignCommand   string // x4_sign.go: mygo's windows.signCommand
}

// x4Flags registers the x4 flags (before flag.Parse).
func (p *packer) x4Flags() {
	flag.StringVar(&p.x4.serverPatches, "server-patches", os.Getenv("ALMA_SERVER_PATCHES"), "directory of the server patches and their SERIES file, applied to a copy of the repo before `pnpm build:server` (default <desktop-native>/server-patches); \"none\" ships the repo's bin/server.mjs as it is, without the native app's server routes")
	flag.BoolVar(&p.x4.signDryRun, "sign-dry-run", false, "print the codesign/notarytool/signtool commands a signed release would run, and package unsigned")
	p.x4SignFlags()
	flag.BoolVar(&p.x4.requireAnalytics, "require-analytics", os.Getenv("ALMA_REQUIRE_ANALYTICS") == "1", "fail unless VITE_PUBLIC_POSTHOG_KEY is set (env or repo .env files), so a release cannot ship without usage analytics; implied by -require-signing")
	flag.BoolVar(&p.x4.rpm, "rpm", true, "Linux: also make <product>-<v>-linux-<arch>.rpm next to the .deb")
}

// x4ServerMJS is the server bundle stage() copies.
func (p *packer) x4ServerMJS() string {
	if p.x4.serverMJS != "" {
		return p.x4.serverMJS
	}
	return filepath.Join(p.repo, "bin", "server.mjs")
}

// x4PatchedServer builds the patched server bundle. It reports false when
// patches are turned off, so ensureServer goes on with the repo's bundle.
func (p *packer) x4PatchedServer() (bool, error) {
	dir := p.x4.serverPatches
	if dir == "none" {
		logf("WARNING: -server-patches none: the sidecar is the repo's bin/server.mjs without the native app's server patches (IAB host, plugin channel, OAuth sign-in, tool cookies, mail and quit events, native updates); those features will not work")
		return false, nil
	}
	if dir == "" {
		dir = filepath.Join(p.wt, "server-patches")
	}
	series, err := x4ReadSeries(dir)
	if err != nil {
		return false, err
	}
	if !exists(filepath.Join(p.repo, "scripts", "build-server.ts")) {
		return false, fmt.Errorf("%s is not the Alma repo (no scripts/build-server.ts); pass -repo", p.repo)
	}
	if x4AllUpstream(series) {
		// Every patch is in the repo's own source now: build the repo's
		// server as it is and only prove the bundle carries each one.
		mjs := filepath.Join(p.repo, "bin", "server.mjs")
		if !p.serverBuilt(mjs) || p.rebuildServer {
			logf("pnpm build:server in %s", p.repo)
			if err := command(p.repo, nil, "pnpm", "build:server"); err != nil {
				return false, err
			}
		}
		if err := x4CheckMarkers(mjs, series); err != nil {
			return false, err
		}
		logf("Server patches: all %d are upstream, and %s carries each", len(series), mjs)
		p.x4.serverMJS = mjs
		return true, nil
	}
	if !exists(filepath.Join(p.repo, "node_modules")) {
		return false, fmt.Errorf("%s has no node_modules: run pnpm install there first", p.repo)
	}
	src := filepath.Join(p.wt, "build", ".pack", "server-src")
	if err := os.RemoveAll(src); err != nil {
		return false, err
	}
	logf("Copying the repo to %s for the server patches", src)
	if err := x4CopyRepo(p.repo, src, p.wt); err != nil {
		return false, err
	}
	for _, s := range series {
		if s.name == x4Upstream {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, s.name))
		if err != nil {
			return false, err
		}
		applied, err := x4ApplyPatch(src, b)
		if err != nil {
			return false, fmt.Errorf("server patch %s no longer applies to %s: %w (rebase it: see PACKAGING.md, Server patches)", s.name, p.repo, err)
		}
		if applied {
			logf("Applied server patch %s", s.name)
		} else {
			logf("Server patch %s is already in the repo", s.name)
		}
	}
	logf("pnpm build:server (patched)")
	if err := command(src, nil, "pnpm", "run", "build:server"); err != nil {
		return false, err
	}
	mjs := filepath.Join(src, "bin", "server.mjs")
	if err := x4CheckMarkers(mjs, series); err != nil {
		return false, err
	}
	p.x4.serverMJS = mjs
	return true, nil
}

type x4SeriesEntry struct {
	name   string // patch file, or x4Upstream
	marker string // a string the built bundle carries once it is in
}

// x4Upstream, in place of a patch file in SERIES, says the change is in
// the repo's own source: nothing is applied, the marker is still checked.
const x4Upstream = "-"

func x4AllUpstream(series []x4SeriesEntry) bool {
	for _, s := range series {
		if s.name != x4Upstream {
			return false
		}
	}
	return true
}

func x4ReadSeries(dir string) ([]x4SeriesEntry, error) {
	b, err := os.ReadFile(filepath.Join(dir, "SERIES"))
	if err != nil {
		return nil, fmt.Errorf("server patches: %w (pass -server-patches DIR, or none)", err)
	}
	var out []x4SeriesEntry
	listed := map[string]bool{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			return nil, fmt.Errorf("%s:%d: want \"<file>.patch <marker>\"", filepath.Join(dir, "SERIES"), i+1)
		}
		out = append(out, x4SeriesEntry{f[0], f[1]})
		listed[f[0]] = true
	}
	// A patch file left out of SERIES would silently not ship.
	all, _ := filepath.Glob(filepath.Join(dir, "*.patch"))
	for _, p := range all {
		if !listed[filepath.Base(p)] {
			return nil, fmt.Errorf("server patch %s is not in %s", filepath.Base(p), filepath.Join(dir, "SERIES"))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s lists no patches", filepath.Join(dir, "SERIES"))
	}
	return out, nil
}

// x4CheckMarkers proves the bundle carries every patch.
func x4CheckMarkers(mjs string, series []x4SeriesEntry) error {
	b, err := os.ReadFile(mjs)
	if err != nil {
		return err
	}
	var missing []string
	for _, s := range series {
		if !bytes.Contains(b, []byte(s.marker)) {
			missing = append(missing, fmt.Sprintf("%s (%q)", s.name, s.marker))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s lacks server patches: %s", mjs, strings.Join(missing, ", "))
	}
	return nil
}

// x4RepoSkip are top-level entries of the repo the server build never
// reads.
var x4RepoSkip = map[string]bool{
	"node_modules": true, "out": true, "dist": true, "dist-electron": true, "release": true,
	"android-native": true, "ios": true, "ios-native": true, "website": true, "design-assets": true,
	"postmortem": true, "diaries": true, "eval": true, "vendor": true, "community-web": true,
	"relay-server": true, "build": true,
}

// x4CopyRepo copies what the server build reads, and links node_modules.
func x4CopyRepo(repo, dst, wt string) error {
	entries, err := os.ReadDir(repo)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		from := filepath.Join(repo, name)
		if strings.HasPrefix(name, ".") || x4RepoSkip[name] || x4SameDir(from, wt) {
			continue
		}
		if err := copyTree(from, filepath.Join(dst, name)); err != nil {
			return fmt.Errorf("copy %s: %w", name, err)
		}
	}
	os.Remove(filepath.Join(dst, "bin", "server.mjs"))
	return os.Symlink(filepath.Join(repo, "node_modules"), filepath.Join(dst, "node_modules"))
}

func x4SameDir(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// A unified diff, as `diff -ruN` and git write it.
type x4FilePatch struct {
	path  string // relative to the root, without the a/ b/ prefix
	isNew bool   // the old side is empty (diff -N)
	hunks []x4Hunk
}

type x4Hunk struct {
	header   string
	oldStart int // 1-based
	old, new []string
}

func x4ParsePatch(b []byte) ([]x4FilePatch, error) {
	var files []x4FilePatch
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	strip := func(s string) string {
		if i := strings.IndexByte(s, '\t'); i >= 0 {
			s = s[:i]
		}
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "a/") || strings.HasPrefix(s, "b/") {
			s = s[2:]
		}
		return s
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(l, "--- ") || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ ") {
			continue
		}
		fp := x4FilePatch{path: strip(lines[i+1][4:])}
		if strings.HasPrefix(l[4:], "/dev/null") {
			fp.isNew = true
		}
		if fp.path == "" || fp.path == "/dev/null" || strings.Contains(fp.path, "..") || filepath.IsAbs(fp.path) {
			return nil, fmt.Errorf("bad file name in %q", lines[i+1])
		}
		i += 2
		for i < len(lines) && strings.HasPrefix(lines[i], "@@ ") {
			h, next, err := x4ParseHunk(lines, i)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", fp.path, err)
			}
			if h.oldStart == 0 && len(h.old) == 0 && len(fp.hunks) == 0 {
				fp.isNew = true
			}
			fp.hunks = append(fp.hunks, h)
			i = next
		}
		if len(fp.hunks) == 0 {
			return nil, fmt.Errorf("%s: no hunks", fp.path)
		}
		files = append(files, fp)
		i-- // the loop's i++
	}
	if len(files) == 0 {
		return nil, errors.New("no file diffs in the patch")
	}
	return files, nil
}

// x4ParseHunk reads the hunk at lines[i], counting lines by its header.
func x4ParseHunk(lines []string, i int) (x4Hunk, int, error) {
	hdr := lines[i]
	var h x4Hunk
	h.header = hdr
	f := strings.Fields(hdr)
	if len(f) < 4 || f[0] != "@@" || f[3] != "@@" {
		return h, 0, fmt.Errorf("bad hunk header %q", hdr)
	}
	rng := func(s string) (int, int, error) {
		s = s[1:]
		a, b, ok := strings.Cut(s, ",")
		start, err := strconv.Atoi(a)
		if err != nil {
			return 0, 0, err
		}
		n := 1
		if ok {
			if n, err = strconv.Atoi(b); err != nil {
				return 0, 0, err
			}
		}
		return start, n, nil
	}
	oldStart, oldN, err1 := rng(f[1])
	_, newN, err2 := rng(f[2])
	if err1 != nil || err2 != nil {
		return h, 0, fmt.Errorf("bad hunk header %q", hdr)
	}
	h.oldStart = oldStart
	i++
	for oldN > 0 || newN > 0 {
		if i >= len(lines) {
			return h, 0, fmt.Errorf("hunk %q ends early", hdr)
		}
		l := lines[i]
		i++
		if l == "" { // an empty context line some tools write without its space
			l = " "
		}
		switch l[0] {
		case ' ':
			h.old = append(h.old, l[1:])
			h.new = append(h.new, l[1:])
			oldN--
			newN--
		case '-':
			h.old = append(h.old, l[1:])
			oldN--
		case '+':
			h.new = append(h.new, l[1:])
			newN--
		case '\\':
			return h, 0, fmt.Errorf("hunk %q: \"\\ No newline at end of file\" is not supported", hdr)
		default:
			return h, 0, fmt.Errorf("hunk %q: unexpected line %q", hdr, l)
		}
		if oldN < 0 || newN < 0 {
			return h, 0, fmt.Errorf("hunk %q: more lines than its header says", hdr)
		}
	}
	if i < len(lines) && strings.HasPrefix(lines[i], `\`) {
		return h, 0, fmt.Errorf("hunk %q: \"\\ No newline at end of file\" is not supported", hdr)
	}
	return h, i, nil
}

// x4ApplyPatch applies a patch under root. Context must match exactly
// (hunks may move, as patch's offsets, but never fuzz). It reports false
// when the patch is already in: every hunk matches reversed. A patch that
// is neither is an error naming the file and hunk, and nothing is written.
func x4ApplyPatch(root string, patch []byte) (bool, error) {
	files, err := x4ParsePatch(patch)
	if err != nil {
		return false, err
	}
	results := map[string][]string{}
	var firstErr error
	for _, fp := range files {
		out, err := x4ApplyFile(root, fp, false)
		if err != nil {
			firstErr = err
			break
		}
		results[fp.path] = out
	}
	if firstErr != nil {
		for _, fp := range files {
			if _, err := x4ApplyFile(root, fp, true); err != nil {
				return false, firstErr
			}
		}
		return false, nil // already applied
	}
	for _, fp := range files {
		p := filepath.Join(root, filepath.FromSlash(fp.path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return false, err
		}
		mode := os.FileMode(0o644)
		if st, err := os.Stat(p); err == nil {
			mode = st.Mode().Perm()
		}
		data := strings.Join(results[fp.path], "\n")
		if len(results[fp.path]) > 0 {
			data += "\n"
		}
		if err := os.WriteFile(p, []byte(data), mode); err != nil {
			return false, err
		}
	}
	return true, nil
}

// x4ApplyFile returns the file's lines with fp applied (or, reverse, with
// it checked as applied).
func x4ApplyFile(root string, fp x4FilePatch, reverse bool) ([]string, error) {
	p := filepath.Join(root, filepath.FromSlash(fp.path))
	b, err := os.ReadFile(p)
	var lines []string
	switch {
	case err == nil:
		if bytes.Contains(b, []byte("\r\n")) {
			return nil, fmt.Errorf("%s has CRLF line ends", fp.path)
		}
		s := string(b)
		if s != "" && !strings.HasSuffix(s, "\n") {
			return nil, fmt.Errorf("%s does not end in a newline", fp.path)
		}
		if s != "" {
			lines = strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		}
		if fp.isNew && !reverse {
			return nil, fmt.Errorf("%s: the patch creates it, but it exists", fp.path)
		}
	case os.IsNotExist(err) && fp.isNew && !reverse:
	default:
		return nil, fmt.Errorf("%s: %w", fp.path, err)
	}
	offset, floor := 0, 0
	for _, h := range fp.hunks {
		from, to := h.old, h.new
		if reverse {
			from, to = h.new, h.old
		}
		want := h.oldStart - 1 + offset
		if h.oldStart == 0 {
			want = 0
		}
		at := x4Find(lines, from, want, floor)
		if at < 0 {
			if reverse {
				return nil, fmt.Errorf("%s: hunk %s is not in the file", fp.path, h.header)
			}
			return nil, fmt.Errorf("%s: hunk %s does not match (its context or removed lines changed)", fp.path, h.header)
		}
		next := make([]string, 0, len(lines)-len(from)+len(to))
		next = append(next, lines[:at]...)
		next = append(next, to...)
		next = append(next, lines[at+len(from):]...)
		lines = next
		offset += len(to) - len(from) + (at - want)
		floor = at + len(to)
	}
	return lines, nil
}

// x4Find is where block occurs in lines at or after floor, nearest to want.
func x4Find(lines, block []string, want, floor int) int {
	match := func(at int) bool {
		if at < floor || at+len(block) > len(lines) {
			return false
		}
		for i, l := range block {
			if lines[at+i] != l {
				return false
			}
		}
		return true
	}
	if len(block) == 0 {
		if want < floor {
			want = floor
		}
		if want > len(lines) {
			want = len(lines)
		}
		return want
	}
	for d := 0; d <= len(lines); d++ {
		if match(want + d) {
			return want + d
		}
		if d > 0 && match(want-d) {
			return want - d
		}
	}
	return -1
}
