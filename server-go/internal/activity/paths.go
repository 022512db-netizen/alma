package activity

import (
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
)

// within is isPathWithin for two clean absolute POSIX paths
// (path.relative compares them byte for byte).
func within(root, target string) bool {
	if root == "/" {
		return true
	}
	return target == root || strings.HasPrefix(target, root+"/")
}

// realLenient is realPathLenient: the real path of the longest existing
// prefix with the rest appended. An error other than "does not exist"
// (Node walks up past any error) defers.
func realLenient(target string) (string, error) {
	existing := filepath.Clean(target)
	var rest []string
	for {
		real, err := filepath.EvalSymlinks(existing)
		if err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", httpx.ErrDefer
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return filepath.Clean(target), nil
		}
		rest = append(rest, filepath.Base(existing))
		existing = parent
	}
}

// realPathWithin is pathContainment.realPathWithin(root, path.resolve(file))
// for absolute POSIX root and file: the lexical path when it stays inside
// root both lexically and after symlinks, else ok=false.
//
// realpathSync.native also returns the on-disk letter case on a
// case-insensitive volume, which EvalSymlinks does not; where that could
// change the answer (macOS, the two checks disagree ignoring case) this
// defers.
func realPathWithin(root, file string) (string, bool, error) {
	if strings.ContainsRune(file, 0) {
		return "", false, nil
	}
	if strings.ContainsRune(root, 0) {
		return "", false, httpx.ErrDefer
	}
	full := filepath.Clean(file)
	cleanRoot := filepath.Clean(root)
	if !within(cleanRoot, full) {
		return "", false, nil
	}
	rr, err := realLenient(cleanRoot)
	if err != nil {
		return "", false, err
	}
	rf, err := realLenient(full)
	if err != nil {
		return "", false, err
	}
	ok := within(rr, rf)
	if runtime.GOOS == "darwin" && ok != within(strings.ToLower(rr), strings.ToLower(rf)) {
		return "", false, httpx.ErrDefer
	}
	if !ok {
		return "", false, nil
	}
	return full, true, nil
}
