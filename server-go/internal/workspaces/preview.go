package workspaces

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/fsbrowse"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// B33: GET preview/detect and preview/html-files for a local workspace
// (detectProjectType and getHtmlFiles in electron/previewServerManager.ts).
// They only read the workspace folder (B73 runs the servers themselves,
// previewserver.go); a remote workspace (the daemon's glob and detect) defers, and
// so do a stored path that is not clean and absolute (Node's
// split-by-separator depth count shifts on those), and a file name that is
// not UTF-8.

// previewWorkspace is the local workspace whose folder the preview routes
// read; nil when the handler wrote a 404 or Node should answer.
func (s *Service) previewWorkspace(w http.ResponseWriter, r *http.Request) (string, error) {
	db := s.db()
	if db == nil {
		return "", errDefer
	}
	ws, err := s.lookup(w, r, db)
	if err != nil {
		return "", err
	}
	if ws == nil {
		return "", nil
	}
	p := ws.Path()
	if ws.RemoteHostID() != "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return "", errDefer
	}
	return p, nil
}

func (s *Service) previewDetect(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	p, err := s.previewWorkspace(w, r)
	if err != nil || p == "" {
		return err
	}
	typ, command, port, ok := detectProjectType(p)
	if !ok {
		return errDefer
	}
	httpx.JSON(w, r, 200, obj("type", typ, "command", command, "defaultPort", port))
	return nil
}

func (s *Service) previewHTMLFiles(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	p, err := s.previewWorkspace(w, r)
	if err != nil || p == "" {
		return err
	}
	files, ok := findHTMLFiles(p, p, 3)
	if !ok {
		return errDefer
	}
	l := make([]any, len(files))
	for i, f := range files {
		l[i] = f
	}
	httpx.JSON(w, r, 200, obj("htmlFiles", l))
	return nil
}

// detectProjectType is PreviewServerManager.detectProjectType's type,
// command and defaultPort; ok=false where Go cannot tell.
func detectProjectType(dir string) (typ, command string, port int, ok bool) {
	pkgPath := filepath.Join(dir, "package.json")
	if exists(pkgPath) {
		// readFileSync + JSON.parse; any failure (a directory, a BOM, bad
		// JSON, null's .dependencies) is caught and falls through.
		if data, err := os.ReadFile(pkgPath); err == nil {
			if v, err := jsonx.Parse(data); err == nil {
				if pkg, isObj := jsonx.AsObject(v); isObj {
					// {...dependencies, ...devDependencies}: only an object
					// spreads a "vite" key; devDependencies' wins.
					var vite any
					if d, ok := jsonx.AsObject(pkg.Val("dependencies")); ok && d.Has("vite") {
						vite = d.Val("vite")
					}
					if d, ok := jsonx.AsObject(pkg.Val("devDependencies")); ok && d.Has("vite") {
						vite = d.Val("vite")
					}
					if jsonx.Truthy(vite) {
						return "bun-vite", "bun", 5173, true
					}
					if sc, ok := jsonx.AsObject(pkg.Val("scripts")); ok && jsonx.Truthy(sc.Val("dev")) {
						return "bun-dev", "bun", 3000, true
					}
				}
				// null throws (caught); a string, number, boolean or array
				// has neither key: fall through.
			}
		}
	}
	html, ok := findHTMLFiles(dir, dir, 3)
	if !ok {
		return "", "", 0, false
	}
	if exists(filepath.Join(dir, "index.html")) || len(html) > 0 {
		return "static", "", 3000, true
	}
	return "unknown", "", 3000, true
}

// findHTMLFiles is PreviewServerManager.findHtmlFiles for a clean absolute
// base: depth counted by separators, dot folders and node_modules skipped,
// symlinks neither followed nor listed (Dirent types; on Windows any
// reparse point is a link, as libuv has it), readdir errors swallowed,
// names in readdir's order (bytes; the file system's on Windows). ok=false
// for a name that is not UTF-8, or on Windows one a lone surrogate became
// U+FFFD in (Node would decode it lossily, differently).
func findHTMLFiles(dir, base string, maxDepth int) ([]string, bool) {
	sep := string(filepath.Separator)
	if len(strings.Split(dir, sep))-len(strings.Split(base, sep)) >= maxDepth {
		return nil, true
	}
	entries, err := fsbrowse.ReadDir(dir)
	if err != nil {
		return nil, true
	}
	win := runtime.GOOS == "windows"
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !utf8.ValidString(name) || (win && strings.ContainsRune(name, utf8.RuneError)) {
			return nil, false
		}
		full := filepath.Join(dir, name)
		isDir, isFile := e.Type().IsDir(), e.Type().IsRegular()
		if win {
			d, link, ok := fsbrowse.EntryKind(e)
			if !ok {
				return nil, false
			}
			isDir, isFile = d && !link, !d && !link
		}
		if isDir && !strings.HasPrefix(name, ".") && name != "node_modules" {
			sub, ok := findHTMLFiles(full, base, maxDepth)
			if !ok {
				return nil, false
			}
			out = append(out, sub...)
		} else if isFile && (strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".htm")) {
			rel, err := filepath.Rel(base, full)
			if err != nil {
				return nil, false
			}
			out = append(out, rel)
		}
	}
	return out, true
}
