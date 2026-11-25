// Package trash moves a file or folder to the user's trash, as Electron's
// shell.trashItem does for the server's own folders (a deleted chat's
// session workspace, G22). It never deletes: when the item cannot go to
// the trash (another volume, no trash, a platform without a port) the
// error says so and the item stays where it is.
//
//   - macOS: a rename into ~/.Trash, Finder's naming for a taken name
//     ("name 2", "name 3"…). An item on another volume is not moved
//     (Electron would use that volume's .Trashes) and errors.
//   - Linux: the freedesktop.org home trash ($XDG_DATA_HOME/Trash, else
//     ~/.local/share/Trash): the .trashinfo first, then the rename.
//   - Windows and the rest: ErrUnsupported (the caller leaves the work to
//     Node, whose Electron has the recycle bin).
package trash

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// ErrUnsupported: this platform has no Go trash.
var ErrUnsupported = errors.New("trash: not supported on this platform")

// Supported is whether Item can move anything here (else every call is
// ErrUnsupported), for a caller that must choose before it writes.
const Supported = runtime.GOOS == "darwin" || runtime.GOOS == "linux"

// Home is the home folder (tests set it).
var Home = os.UserHomeDir

// Item moves path to the trash.
func Item(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	return item(abs)
}

// candidate is Finder's n-th name for base: "a", "a 2", "a 3", …; a file
// keeps its extension last ("a 2.txt").
func candidate(base string, n int, dir bool) string {
	if n == 1 {
		return base
	}
	ext := ""
	if !dir {
		ext = filepath.Ext(base)
		if ext == base {
			ext = ""
		}
	}
	return strings.TrimSuffix(base, ext) + " " + strconv.Itoa(n) + ext
}
