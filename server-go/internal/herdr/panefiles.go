package herdr

// B62: the pane's folder for the phone to browse, read-only —
// GET /api/herdr/files, /api/herdr/files/content and /api/herdr/files/binary
// in electron/herdr/index.ts. The folder is the pane's cwd in the hub's
// snapshot (asked of Node); the containment check, the tree, the text
// preview and the bytes are Go's.

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/workspaces"
)

// PaneCwd is herdr's cwdOf(pane) in Node (nodebridge.Client.HerdrPaneCwd):
// "" when the pane has no folder, found=false before Node registered the
// herdr routes.
type PaneCwd func(ctx context.Context, pane string) (cwd string, found bool, err error)

// paneQuery is query() for routes that read req.query values with
// String(): a bracketed key (qs makes it an object) is left to Node.
func paneQuery(r *http.Request) (map[string]string, bool) {
	q, ok := query(r)
	if !ok {
		return nil, false
	}
	for k := range q {
		if strings.ContainsAny(k, "[]") {
			return nil, false
		}
	}
	return q, true
}

// realpath is fs.realpathSync.
func realpath(p string) (string, bool) {
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", false
	}
	a, err := filepath.Abs(r)
	return a, err == nil
}

// paneFilePath is paneFilePath in electron/herdr/files.ts: the real path
// of rel inside root, "" when it is missing or leads out.
func paneFilePath(root, rel string) string {
	realRoot, ok := realpath(root)
	if !ok {
		return ""
	}
	rel = strings.TrimLeft(rel, "/")
	p := rel
	if !filepath.IsAbs(rel) {
		p = filepath.Join(realRoot, rel)
	}
	real, ok := realpath(p)
	if !ok {
		return ""
	}
	if real == realRoot {
		return real
	}
	prefix := realRoot
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if strings.HasPrefix(real, prefix) {
		return real
	}
	return ""
}

// paneRoot is paneRoot(): the pane's folder, or a 404 sent (root "").
func (s *Service) paneRoot(w http.ResponseWriter, r *http.Request) (q map[string]string, root string, err error) {
	if s.PaneCwd == nil {
		return nil, "", httpx.ErrDefer
	}
	q, ok := paneQuery(r)
	if !ok {
		return nil, "", httpx.ErrDefer
	}
	cwd, found, err := s.PaneCwd(r.Context(), q["pane"])
	if err != nil || !found {
		return nil, "", httpx.ErrDefer
	}
	if cwd == "" {
		httpx.Error(w, r, http.StatusNotFound, "no folder for this pane")
		return nil, "", nil
	}
	// A relative folder resolves against Node's working directory.
	if !filepath.IsAbs(cwd) {
		return nil, "", httpx.ErrDefer
	}
	return q, cwd, nil
}

func (s *Service) paneFiles(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, root, err := s.paneRoot(w, r)
	if err != nil || root == "" {
		return err
	}
	real := paneFilePath(root, "")
	if real == "" {
		httpx.Error(w, r, http.StatusNotFound, "folder not found")
		return nil
	}
	// One folder at a time (`dir`, Discord: xsw) is Node's for now.
	if r.URL.Query().Has("dir") {
		return httpx.ErrDefer
	}
	// A remote host's workspace is walked by its daemon.
	var db *sql.DB
	if s.DB != nil {
		db = s.DB()
	}
	if db == nil {
		return httpx.ErrDefer
	}
	if remote, err := workspaces.RemotePath(r.Context(), db, real); err != nil || remote {
		return httpx.ErrDefer
	}
	tree, ok := workspaces.Tree(real, q["showHiddenFiles"] == "true")
	if !ok {
		return httpx.ErrDefer // the 500 carries Node's fs error text
	}
	httpx.JSON(w, r, http.StatusOK, obj("files", tree, "root", root))
	return nil
}

func (s *Service) paneFileContent(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q, root, err := s.paneRoot(w, r)
	if err != nil || root == "" {
		return err
	}
	file := paneFilePath(root, q["path"])
	if file == "" {
		httpx.Error(w, r, http.StatusNotFound, "File not found")
		return nil
	}
	vals := url.Values{}
	if v, ok := q["maxBytes"]; ok {
		vals.Set("maxBytes", v)
	}
	maxBytes, ok := workspaces.MaxBytesParam(vals)
	if !ok {
		return httpx.ErrDefer
	}
	res, ok := workspaces.Preview(file, maxBytes)
	if !ok {
		return httpx.ErrDefer // Node's 500 with the fs error
	}
	httpx.JSON(w, r, http.StatusOK, res)
	return nil
}

// sendTypes is mime-types' contentType(extname) as send 1.2 asks it, for
// the extensions checked against Node; any other extension is left to it.
var sendTypes = map[string]string{
	"":      "application/octet-stream",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".heic": "image/heic",
	".pdf":  "application/pdf",
	".zip":  "application/zip",
	".mp4":  "application/mp4",
	".mov":  "video/quicktime",
	".webm": "video/webm",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".txt":  "text/plain; charset=utf-8",
	".log":  "text/plain; charset=utf-8",
	".md":   "text/markdown; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".py":   "application/octet-stream",
	".go":   "application/octet-stream",
}

const paneBinaryLimit = 50 * 1024 * 1024

func (s *Service) paneFileBinary(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	// send's 304/206/412 and HEAD answers, and Windows paths, stay in Node.
	if r.Method != http.MethodGet || runtime.GOOS == "windows" || conditional(r) {
		return httpx.ErrDefer
	}
	q, root, err := s.paneRoot(w, r)
	if err != nil || root == "" {
		return err
	}
	file := paneFilePath(root, q["path"])
	var st os.FileInfo
	if file != "" {
		st, _ = os.Stat(file)
	}
	if st == nil || !st.Mode().IsRegular() {
		httpx.Error(w, r, http.StatusNotFound, "File not found")
		return nil
	}
	if st.Size() > paneBinaryLimit {
		httpx.Error(w, r, http.StatusRequestEntityTooLarge, "Too large to preview")
		return nil
	}
	typ, ok := sendTypes[strings.ToLower(extname(file))]
	if !ok {
		return httpx.ErrDefer
	}
	f, err := os.Open(file)
	if err != nil {
		return httpx.ErrDefer
	}
	defer f.Close()
	if st, err = f.Stat(); err != nil || !st.Mode().IsRegular() {
		return httpx.ErrDefer
	}
	h := w.Header()
	httpx.Common(h)
	h.Set("Cache-Control", "no-store")
	h.Set("Accept-Ranges", "bytes")
	ms := statMs(st.ModTime())
	h.Set("Last-Modified", time.UnixMilli(ms).UTC().Format(http.TimeFormat))
	h.Set("ETag", `W/"`+hexInt(st.Size())+"-"+hexInt(ms)+`"`)
	h.Set("Content-Type", typ)
	h.Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.CopyN(w, f, st.Size())
	return nil
}
