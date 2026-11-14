package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// GitHubBase and RawBase are the hosts downloadFromGitHub and
// fetchLatestVersionFromGitHub read (tests point them at httptest).
var (
	GitHubBase = "https://github.com"
	RawBase    = "https://raw.githubusercontent.com"
)

// isGitHubURL is pluginManager.isGitHubUrl.
func isGitHubURL(s string) bool {
	return strings.HasPrefix(s, "https://github.com/") || strings.HasPrefix(s, "github.com/")
}

type ghRef struct{ owner, repo, branch, path string }

func urlSafe(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("._~/-", c) >= 0
}

// parseGitHubURL is parseGitHubUrl. ok=false is Node's null (an "Invalid
// GitHub URL"); sure=false is a URL whose WHATWG parse this port does not
// reproduce (escapes, a query or fragment, dot segments, other characters).
func parseGitHubURL(s string) (ref ghRef, ok, sure bool) {
	if strings.HasPrefix(s, "github.com/") {
		s = "https://" + s
	}
	rest, has := strings.CutPrefix(s, "https://github.com/")
	if !has {
		return ghRef{}, false, false
	}
	for i := 0; i < len(rest); i++ {
		if !urlSafe(rest[i]) {
			return ghRef{}, false, false
		}
	}
	var parts []string
	for _, p := range strings.Split(rest, "/") {
		if p == "." || p == ".." {
			return ghRef{}, false, false
		}
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return ghRef{}, false, true
	}
	ref = ghRef{owner: parts[0], repo: parts[1], branch: "main"}
	if len(parts) > 3 && parts[2] == "tree" {
		ref.branch = parts[3]
		ref.path = strings.Join(parts[4:], "/")
	}
	return ref, true, true
}

// errFatal is a downloadFromGitHub rejection: its message is Node's.
type errFatal struct{ msg string }

func (e *errFatal) Error() string { return e.msg }

func fatalf(format string, a ...any) error { return &errFatal{fmt.Sprintf(format, a...)} }

// download is downloadFromGitHub: the plugin's files extracted into a new
// temp directory (the caller removes it). An *errFatal is Node's error;
// httpx.ErrDefer is a network failure or an archive whose extraction this
// port does not reproduce byte for byte.
func (s *Service) download(ctx context.Context, url string) (string, error) {
	ref, ok, sure := parseGitHubURL(url)
	if !sure {
		return "", httpx.ErrDefer
	}
	if !ok {
		return "", fatalf("Invalid GitHub URL: %s", url)
	}
	res, err := providers.NetFetch(ctx, s.DB, fmt.Sprintf("%s/%s/%s/archive/refs/heads/%s.zip", GitHubBase, ref.owner, ref.repo, ref.branch), nil)
	if err != nil {
		return "", httpx.ErrDefer
	}
	if !res.OK() {
		return "", fatalf("Failed to download zipball: %d %s", res.Status, res.StatusText)
	}
	zr, err := zip.NewReader(bytes.NewReader(res.Body), int64(len(res.Body)))
	if err != nil {
		return "", httpx.ErrDefer
	}
	prefix := ref.repo + "-" + ref.branch + "/"
	if ref.path != "" {
		prefix += ref.path + "/"
	}
	type ent struct {
		rel string
		f   *zip.File
	}
	var ents []ent
	names := map[string]bool{}
	files := map[string]bool{}
	dirs := map[string]bool{}
	folded := map[string]bool{}
	hasManifest := false
	for _, f := range zr.File {
		n := f.Name
		if n == "" || strings.ContainsAny(n, "\\\x00") || strings.HasPrefix(n, "/") || f.Flags&0x1 != 0 {
			return "", httpx.ErrDefer
		}
		for i := 0; i < len(n); i++ {
			if n[i] >= 0x80 || n[i] < 0x20 {
				return "", httpx.ErrDefer
			}
		}
		isDir := strings.HasSuffix(n, "/")
		if isDir != f.Mode().IsDir() || names[n] || f.Method != zip.Store && f.Method != zip.Deflate {
			return "", httpx.ErrDefer
		}
		names[n] = true
		if !strings.HasPrefix(n, prefix) {
			continue
		}
		rel := strings.TrimSuffix(n[len(prefix):], "/")
		if rel == "" {
			continue
		}
		for _, seg := range strings.Split(rel, "/") {
			if seg == "" || seg == "." || seg == ".." {
				return "", httpx.ErrDefer
			}
		}
		if isDir {
			dirs[rel] = true
		} else {
			if files[rel] || folded[strings.ToLower(rel)] {
				return "", httpx.ErrDefer
			}
			files[rel] = true
			folded[strings.ToLower(rel)] = true
			if rel == "manifest.json" {
				hasManifest = true
			}
		}
		for d := filepath.ToSlash(filepath.Dir(rel)); d != "."; d = filepath.ToSlash(filepath.Dir(d)) {
			dirs[d] = true
		}
		ents = append(ents, ent{rel, f})
	}
	for f := range files {
		if dirs[f] {
			return "", httpx.ErrDefer
		}
	}
	tmp, err := os.MkdirTemp(os.TempDir(), "alma-plugin-")
	if err != nil {
		return "", httpx.ErrDefer
	}
	fail := func(err error) (string, error) {
		os.RemoveAll(tmp)
		return "", err
	}
	for _, e := range ents {
		p := filepath.Join(tmp, filepath.FromSlash(e.rel))
		if e.f.Mode().IsDir() {
			if err := os.MkdirAll(p, 0o777); err != nil {
				return fail(httpx.ErrDefer)
			}
			continue
		}
		rc, err := e.f.Open()
		if err != nil {
			return fail(httpx.ErrDefer)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return fail(httpx.ErrDefer)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			return fail(httpx.ErrDefer)
		}
		if err := os.WriteFile(p, data, 0o666); err != nil {
			return fail(httpx.ErrDefer)
		}
	}
	if !hasManifest {
		where := ref.path
		if where == "" {
			where = "repository root"
		}
		return fail(fatalf("No manifest.json found in %s", where))
	}
	return tmp, nil
}

// copyPlan is fs.cpSync(src, dst, { recursive: true }) for a tree of
// plain directories and regular files, checked before anything is
// written: an existing dst is merged into, files overwritten, modes
// copied (libuv's copyfile fchmods; a directory cp creates gets its
// source's mode). Symlinks, special files, a type clash with what dst
// holds, or overlapping trees defer. fresh: dst is removed before apply,
// so what it holds now does not matter.
type copyPlan struct {
	src, dst string
	items    []copyItem
}

type copyItem struct {
	rel  string
	mode fs.FileMode
}

func planCopy(src, dst string, fresh bool) (*copyPlan, error) {
	if overlaps(src, dst) {
		return nil, httpx.ErrDefer
	}
	pl := &copyPlan{src: src, dst: dst}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return httpx.ErrDefer
		}
		rel, _ := filepath.Rel(src, p)
		if !fresh {
			if t, err := os.Lstat(filepath.Join(dst, rel)); err == nil {
				if t.Mode()&fs.ModeSymlink != 0 || t.IsDir() != info.IsDir() || !t.IsDir() && !t.Mode().IsRegular() {
					return httpx.ErrDefer
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return httpx.ErrDefer
			}
		}
		pl.items = append(pl.items, copyItem{rel, info.Mode()})
		return nil
	})
	if err != nil {
		return nil, httpx.ErrDefer
	}
	return pl, nil
}

func (pl *copyPlan) apply() error {
	if err := os.MkdirAll(filepath.Dir(pl.dst), 0o777); err != nil {
		return err
	}
	var made []copyItem
	for _, it := range pl.items {
		s, d := filepath.Join(pl.src, it.rel), filepath.Join(pl.dst, it.rel)
		if it.mode.IsDir() {
			if _, err := os.Lstat(d); errors.Is(err, fs.ErrNotExist) {
				if err := os.Mkdir(d, 0o777); err != nil {
					return err
				}
				made = append(made, it)
			}
			continue
		}
		data, err := os.ReadFile(s)
		if err != nil {
			return err
		}
		if err := os.WriteFile(d, data, it.mode.Perm()); err != nil {
			return err
		}
		if err := os.Chmod(d, it.mode.Perm()); err != nil {
			return err
		}
	}
	for i := len(made) - 1; i >= 0; i-- {
		_ = os.Chmod(filepath.Join(pl.dst, made[i].rel), made[i].mode.Perm())
	}
	return nil
}

func overlaps(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	in := func(x, y string) bool {
		r, err := filepath.Rel(y, x)
		return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
	}
	return in(a, b) || in(b, a)
}

// notExist is existsSync's false: a missing path or a non-directory on it.
func notExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
