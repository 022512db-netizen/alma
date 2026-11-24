package app

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// A chat in Uncategorized works in a folder of its own (a session
// workspace, ~/Documents/Alma/<day>/<name>), and what it made sits in that
// folder's outputs/. Moving the chat to a project moves those outputs into
// the project's outputs/ too, so the chat's files and its Outputs panel
// (which reads paths against the chat's folder) follow it. Each moved entry
// leaves a link behind at its old path, so a link an earlier reply gave
// still opens it. This is the move to an existing project; New project…
// for a chat alone in its folder moves the whole folder on the server
// instead (mvAdopt, sidebar_move.go).

// mvOutputsDir is the folder the outputs live in.
const mvOutputsDir = "outputs"

// mvCarryOutputs moves the outputs of thread id's own chat folder from
// workspace from into project to, before the thread is refiled. Runs off
// the UI thread; anything it cannot move stays where it was.
func mvCarryOutputs(ctx context.Context, c *api.Client, from string, to *api.Workspace, shared bool) {
	if c == nil || from == "" || to == nil || to.RemoteHostID != nil || to.Path == "" || shared {
		return
	}
	src, err := c.ArtWorkspace(ctx, from)
	if err != nil || src == nil || !src.IsSession || src.ShowInList || src.RemoteHostID != nil || src.Path == "" {
		return
	}
	mvMoveOutputs(filepath.Join(src.Path, mvOutputsDir), filepath.Join(to.Path, mvOutputsDir))
}

// mvMoveOutputs moves every entry of src into dst, a name that is taken
// getting " 2", " 3"… before its extension, and links the old path to the
// new one. It returns how many entries moved.
func mvMoveOutputs(src, dst string) int {
	ents, err := os.ReadDir(src)
	if err != nil || len(ents) == 0 {
		return 0
	}
	if same, _ := filepath.Rel(src, dst); same == "." {
		return 0
	}
	n := 0
	for _, e := range ents {
		if e.Type()&os.ModeSymlink != 0 || strings.HasPrefix(e.Name(), ".") {
			continue // a link from an earlier move, or .DS_Store and the like
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return n
		}
		from := filepath.Join(src, e.Name())
		to := mvFreeName(dst, e.Name())
		if err := os.Rename(from, to); err != nil {
			continue // another volume or in use: leave it
		}
		_ = os.Symlink(to, from)
		n++
	}
	return n
}

// mvFreeName is dir/name, or dir/"name 2.ext"… when that is taken.
func mvFreeName(dir, name string) string {
	p := filepath.Join(dir, name)
	if _, err := os.Lstat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		p = filepath.Join(dir, base+" "+strconv.Itoa(i)+ext)
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
	}
}
