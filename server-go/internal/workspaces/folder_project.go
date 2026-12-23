package workspaces

// ProjectForFolder: the project a chat goes on in when its work began in a
// folder, as when a Herdr agent's task is handed off to Alma. Without it the
// chat fell into the default workspace: listed under Chats, and working in
// another folder than the task's (Discord: 毛丁).

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ProjectForFolder is the id of the workspace for a folder on this computer:
// the project the folder is in, looked for from it up to its git top level
// (outside git, up to the home folder), else a new one for that top level.
// A folder that makes no project of its own (the home folder, a temporary
// one, a linked worktree or a submodule) gets the hidden row resolve-path
// makes. "" when the folder is not here, or its project was archived.
func (s *Service) ProjectForFolder(ctx context.Context, folder string) (string, error) {
	db := s.db()
	if db == nil {
		return "", errors.New("the database is not open")
	}
	dir, ok := resolvePathClean(folder)
	if !ok {
		return "", nil
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", nil
	}
	home, _ := os.UserHomeDir()
	root := ""
	if up, err := (&git{cwd: dir}).runTimeout(5*time.Second, "rev-parse", "--show-cdup"); err == nil {
		root = filepath.Clean(filepath.Join(dir, strings.TrimSpace(up)))
	}
	for d := dir; ; {
		ws, err := queryOne(ctx, db, `"path" = ? AND "remote_host_id" IS NULL AND "archived_at" IS NULL AND "is_temporary" = 0 AND ("show_in_list" = 1 OR "is_worktree" = 1)`, d)
		if err != nil {
			return "", err
		}
		if ws != nil {
			return ws.ID(), nil
		}
		up := filepath.Dir(d)
		if d == root || up == d || (root == "" && (d == home || up == home)) {
			break
		}
		d = up
	}
	if root == "" {
		root = dir
	}
	return s.addFolderProject(ctx, db, root, ownProject(root, home))
}

func (s *Service) addFolderProject(ctx context.Context, db *sql.DB, root string, listed bool) (string, error) {
	existing, err := queryOne(ctx, db, `"path" = ? AND "remote_host_id" IS NULL`, root)
	if err != nil {
		return "", err
	}
	if existing != nil {
		if jsonx.Truthy(existing.ArchivedAt()) || existing.IsTemporary() {
			return "", nil
		}
		if !listed || existing.bool("isSession") {
			return existing.ID(), nil
		}
		// A hidden row (a Herdr chat's dock) becomes the project, as when
		// its folder is added by hand.
		shown, err := updateRow(ctx, db, existing.ID(), []string{"show_in_list"}, []any{1})
		if err != nil {
			return "", err
		}
		if shown != nil {
			s.effect("workspace_created", shown.obj)
		}
		return existing.ID(), nil
	}
	name := filepath.Base(root)
	if name == "" || name == string(filepath.Separator) || name == "." {
		name = root
	}
	now := nowISO()
	ws, err := insertWorkspace(ctx, db, newWorkspace{path: root, name: name, showInList: listed, createdAt: now, updatedAt: now})
	if err != nil || ws == nil {
		return "", err
	}
	if listed {
		s.effect("workspace_created", ws.obj)
	}
	return ws.ID(), nil
}

// folderTempDirs are where temporary folders live, besides os.TempDir.
var folderTempDirs = []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}

// ownProject reports whether a folder may be listed as a project unasked.
func ownProject(root, home string) bool {
	if root == home || filepath.Dir(root) == root {
		return false
	}
	for _, t := range append([]string{filepath.Clean(os.TempDir())}, folderTempDirs...) {
		if root == t || strings.HasPrefix(root, t+string(filepath.Separator)) {
			return false
		}
	}
	// .git is a file in a linked worktree and in a submodule.
	fi, err := os.Lstat(filepath.Join(root, ".git"))
	return err != nil || fi.IsDir()
}
