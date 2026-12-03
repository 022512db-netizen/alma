package workspaces

// POST /api/workspaces/resolve-path {path}: the workspace a folder on this
// computer belongs to (electron/workspaceResolvePath.ts). The folder's git
// top level, found with --show-cdup so a symlinked path keeps its own
// spelling, or the folder itself outside git; a local row at that path is
// returned as it is, else a hidden, non-temporary row is made.

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/nodepath"
)

func resolvePathClean(raw any) (string, bool) {
	p, ok := raw.(string)
	if !ok {
		return "", false
	}
	p = winLongPath(strings.TrimSpace(p))
	if p == "" || strings.ContainsRune(p, 0) || !nodepath.IsAbs(p) {
		return "", false
	}
	return nodepath.Resolve(p), true
}

func (s *Service) resolvePath(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	db := s.db()
	if db == nil {
		return errDefer
	}
	b, ok := body(r, raw, over)
	if !ok {
		return errDefer
	}
	v := b.Val("path")
	dir, ok := resolvePathClean(v)
	if !ok {
		if p, isStr := v.(string); isStr && strings.TrimSpace(p) != "" && !strings.ContainsRune(p, 0) {
			httpx.Error(w, r, 400, "path must be absolute")
		} else {
			httpx.Error(w, r, 400, "path is required")
		}
		return nil
	}
	ctx := r.Context()
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		// Not a folder here: the remote workspace it is in, or on Windows
		// the same folder inside WSL (wsl_path.go).
		posix := posixFolder(v.(string))
		found := false
		if posix != "" {
			rows, err := queryAll(ctx, db, ` WHERE "remote_host_id" IS NOT NULL`)
			if err != nil {
				return err
			}
			if ws := remoteRowFor(posix, rows); ws != nil {
				httpx.JSON(w, r, 200, ws.obj)
				return nil
			}
			if runtime.GOOS == "windows" {
				for _, d := range wslUNCDirs(posix, listWslDistros()) {
					if statDirWithin(d, 4*time.Second) {
						dir, found = d, true
						break
					}
				}
			}
		}
		if !found {
			httpx.Error(w, r, 404, "Folder not found")
			return nil
		}
	}
	root := dir
	if up, err := (&git{cwd: dir}).runTimeout(5*time.Second, "rev-parse", "--show-cdup"); err == nil {
		if up = strings.TrimSpace(up); up != "" {
			root = filepath.Clean(filepath.Join(dir, up))
		}
	}
	existing, err := queryOne(ctx, db, `"path" = ? AND "remote_host_id" IS NULL`, root)
	if err != nil {
		return err
	}
	if existing != nil {
		httpx.JSON(w, r, 200, existing.obj)
		return nil
	}
	name := filepath.Base(root)
	if name == "" || name == string(filepath.Separator) || name == "." {
		name = root
	}
	now := nowISO()
	ws, err := insertWorkspace(ctx, db, newWorkspace{path: root, name: name, isTemporary: false, showInList: false, createdAt: now, updatedAt: now})
	if err != nil {
		return err
	}
	httpx.JSON(w, r, 200, ws.obj)
	return nil
}
