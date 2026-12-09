package workspaces

// A project's additional folders: parseAdditionalPaths,
// normalizeAdditionalPaths, renderProjectFolders and the route that writes
// them (PUT /api/workspaces/:id/additional-paths, G185) of
// electron/projectFolders.ts.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// MaxAdditionalPaths is MAX_ADDITIONAL_PATHS.
const MaxAdditionalPaths = 32

// foldersHome is os.homedir() and foldersIsDir fs.statSync(p).isDirectory()
// (a test sets them).
var (
	foldersHome  = os.UserHomeDir
	foldersIsDir = func(p string) bool {
		st, err := os.Stat(p)
		return err == nil && st.IsDir()
	}
	foldersGOOS = runtime.GOOS
)

// trimSeps is samePath's trim: trailing separators off all but a
// one-character path.
func trimSeps(p string) string {
	if len(p) > 1 {
		return strings.TrimRight(p, `\/`)
	}
	return p
}

// sameFolder is projectFolders.ts samePath (a and b already resolved when
// local).
func sameFolder(a, b string, remote bool) bool {
	if remote {
		return trimSeps(a) == trimSeps(b)
	}
	x, y := trimSeps(a), trimSeps(b)
	if foldersGOOS == "windows" || foldersGOOS == "darwin" {
		return strings.ToLower(x) == strings.ToLower(y)
	}
	return x == y
}

// normalizeAdditionalPaths is normalizeAdditionalPaths: the folders asked
// for, checked, or the 400 message; ok=false when Node's path module would
// read a path in a way Go does not (left to Node).
func normalizeAdditionalPaths(input any, mainPath string, remote bool) (paths []string, msg string, ok bool) {
	const notList = "paths must be an array of folder paths"
	list, isList := input.([]any)
	if !isList {
		return nil, notList, true
	}
	home := ""
	if !remote {
		h, err := foldersHome()
		if err != nil {
			return nil, "", false
		}
		home = h
		if !filepath.IsAbs(mainPath) {
			return nil, "", false
		}
		mainPath = filepath.Clean(mainPath)
	}
	out := []string{}
	for _, v := range list {
		raw, isStr := v.(string)
		if !isStr {
			return nil, notList, true
		}
		p := jsonx.TrimJS(raw)
		if p == "" {
			continue
		}
		if remote {
			if !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~") {
				return nil, "Not an absolute path: " + raw, true
			}
			if len(p) > 1 {
				p = strings.TrimRight(p, "/")
			}
		} else {
			if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
				if foldersGOOS != "windows" && strings.HasPrefix(p, `~\`) {
					return nil, "", false // path.join keeps the backslash in the name
				}
				p = filepath.Join(home, p[1:])
			}
			if foldersGOOS == "windows" && !filepath.IsAbs(p) && (strings.HasPrefix(p, `\`) || strings.HasPrefix(p, "/")) {
				return nil, "", false // win32 isAbsolute: rooted on the current drive
			}
			if !filepath.IsAbs(p) {
				return nil, "Not an absolute path: " + raw, true
			}
			p = filepath.Clean(p)
			if !foldersIsDir(p) {
				return nil, "Folder not found: " + p, true
			}
		}
		if sameFolder(p, mainPath, remote) {
			continue
		}
		dup := false
		for _, q := range out {
			if sameFolder(q, p, remote) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	if len(out) > MaxAdditionalPaths {
		return nil, fmt.Sprintf("A project can have at most %d additional folders", MaxAdditionalPaths), true
	}
	return out, "", true
}

// PUT /api/workspaces/:id/additional-paths {paths} → the updated workspace,
// broadcast as workspace_updated.
func (s *Service) putAdditionalPaths(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	db := s.db()
	if db == nil {
		return errDefer
	}
	in, ok := cardBody(r, b, over)
	if !ok {
		return errDefer
	}
	ws, err := s.lookup(w, r, db)
	if err != nil || ws == nil {
		return err
	}
	paths, msg, ok := normalizeAdditionalPaths(in.Val("paths"), ws.Path(), ws.RemoteHostID() != "")
	if !ok {
		return errDefer
	}
	if msg != "" {
		httpx.Error(w, r, 400, msg)
		return nil
	}
	var col any // null for none
	if len(paths) > 0 {
		list := make([]any, len(paths))
		for i, p := range paths {
			list[i] = p
		}
		col = string(jsonx.Marshal(list))
	}
	updated, err := updateRow(r.Context(), db, ws.ID(), []string{"additional_paths"}, []any{col})
	if err != nil {
		return err
	}
	if updated == nil {
		httpx.Error(w, r, 404, "Workspace not found")
		return nil
	}
	log.Printf("[workspaces] additional folders of %s set in Go (%d)", ws.ID(), len(paths))
	httpx.JSON(w, r, 200, updated.obj)
	s.effect("workspace_updated", updated.obj)
	return nil
}

// ParseAdditionalPaths is parseAdditionalPaths: the stored column as a
// list, nil for null, bad JSON or anything that is not a string array.
func ParseAdditionalPaths(raw any) []string {
	s, ok := raw.(string)
	if !ok || s == "" {
		return nil
	}
	var v []any
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil
	}
	var out []string
	for _, x := range v {
		p, ok := x.(string)
		if !ok || p == "" {
			continue
		}
		dup := false
		for _, q := range out {
			if q == p {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

// AdditionalPaths is the row's additional folders.
func (w *workspace) AdditionalPaths() []string {
	return ParseAdditionalPaths(w.obj.Val("additionalPaths"))
}

// renderProjectFolders is renderProjectFolders: "" without additional folders.
func renderProjectFolders(mainPath string, additional []string) string {
	if len(additional) == 0 {
		return ""
	}
	lines := []string{
		"<project_folders>",
		"This project spans more than one folder. Working directory (main folder): " + mainPath,
		"Additional folders that are part of this project:",
	}
	for _, p := range additional {
		lines = append(lines, "- "+p)
	}
	lines = append(lines,
		"Read, search and edit files in any of these folders with absolute paths, as freely as in the working directory; run commands there with `cd <folder> && …`. Keep new files in the folder they belong to.",
		"</project_folders>")
	return strings.Join(lines, "\n")
}
