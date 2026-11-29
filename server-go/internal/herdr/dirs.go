package herdr

// GET and POST /api/herdr/dirs (listFolders and makeFolder in
// electron/herdr/files.ts): the subfolders of a folder on this computer,
// and a new folder there, for choosing where a workspace opens from
// another device.
//
// Left to Node: Windows (path.win32 rules), a home folder Go cannot name,
// repeated query keys, a body field that is not a string (String() of an
// array or number), a name outside printable ASCII in the listing (ICU's
// collation), and a file system error with no errno Node's map knows.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/fsbrowse"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// dirsErr is an error listFolders or makeFolder throws: a status of its
// own, or a Node errno (code) that dirsError maps.
type dirsErr struct {
	status int
	msg    string
	code   string
}

// errnoNames are the errnos dirsError gives a status, with libuv's text.
var errnoNames = map[syscall.Errno][3]string{
	syscall.ENOENT:  {"ENOENT", "no such file or directory", "404"},
	syscall.ENOTDIR: {"ENOTDIR", "not a directory", "404"},
	syscall.EACCES:  {"EACCES", "permission denied", "403"},
	syscall.EPERM:   {"EPERM", "operation not permitted", "403"},
	syscall.EEXIST:  {"EEXIST", "file already exists", "409"},
}

// nodeFSError is the error fs.promises.<syscall> throws for err on p;
// ok=false for an errno without a status here (Node answers 500 with its
// own text, which is left to it).
func nodeFSError(err error, syscallName, p string) (*dirsErr, bool) {
	var no syscall.Errno
	if !errors.As(err, &no) {
		return nil, false
	}
	n, ok := errnoNames[no]
	if !ok {
		return nil, false
	}
	status := 404
	switch n[2] {
	case "403":
		status = 403
	case "409":
		status = 409
	}
	return &dirsErr{status: status, msg: n[0] + ": " + n[1] + ", " + syscallName + " '" + p + "'", code: n[0]}, true
}

func (e *dirsErr) write(w http.ResponseWriter, r *http.Request) {
	o := jsonx.NewObject()
	o.Set("error", e.msg)
	if e.code != "" {
		o.Set("code", e.code)
	}
	httpx.JSON(w, r, e.status, o)
}

// folderListing is listFolders' answer.
type folderListing struct {
	path, parent, home string
	dirs               []string
}

func (l *folderListing) object() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("path", l.path)
	if l.parent == "" {
		o.Set("parent", nil)
	} else {
		o.Set("parent", l.parent)
	}
	o.Set("home", l.home)
	dirs := make([]any, len(l.dirs))
	for i, d := range l.dirs {
		dirs[i] = d
	}
	o.Set("dirs", dirs)
	return o
}

// resolveFolder is listFolders' reading of dir: empty or ~ is home, ~/ (or
// ~\) under it, else an absolute path, cleaned as path.resolve does.
func resolveFolder(dir, home string) (string, *dirsErr) {
	p := jsonx.TrimJS(dir)
	switch {
	case p == "" || p == "~":
		p = home
	case strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`):
		p = filepath.Join(home, p[2:])
	}
	if !filepath.IsAbs(p) {
		return "", &dirsErr{status: 400, msg: "absolute path required"}
	}
	return filepath.Clean(p), nil
}

// listFolders lists dir's subfolders; ok=false leaves the answer to Node.
func listFolders(dir string, hidden bool, home string) (*folderListing, *dirsErr, bool) {
	p, derr := resolveFolder(dir, home)
	if derr != nil {
		return nil, derr, true
	}
	f, err := os.Open(p)
	if err != nil {
		e, ok := nodeFSError(err, "scandir", p)
		return nil, e, ok
	}
	entries, err := f.ReadDir(-1) // readdir's own order, as Node pushes them
	f.Close()
	if err != nil {
		e, ok := nodeFSError(err, "scandir", p)
		return nil, e, ok
	}
	// Folders push as readdir gives them; a link's folder only once its
	// stat comes back, after them all.
	dirs := []string{}
	var linked []string
	for _, e := range entries {
		name := e.Name()
		if !hidden && strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, name)
		} else if e.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 { // a junction is ModeIrregular on Windows
			if st, err := os.Stat(filepath.Join(p, name)); err == nil && st.IsDir() {
				linked = append(linked, name)
			}
		}
	}
	dirs = append(dirs, linked...)
	if !fsbrowse.SortNames(dirs) {
		return nil, nil, false
	}
	l := &folderListing{path: p, home: home, dirs: dirs}
	if up := filepath.Dir(p); up != p {
		l.parent = up
	}
	return l, nil, true
}

var badFolderName = regexp.MustCompile(`[/\\\x00]`)

// makeFolder makes name in dir (as listFolders reads it).
func makeFolder(dir, name, home string) (string, *dirsErr, bool) {
	n := jsonx.TrimJS(name)
	if n == "" || n == "." || n == ".." || badFolderName.MatchString(n) {
		return "", &dirsErr{status: 400, msg: "not a folder name"}, true
	}
	p, derr := resolveFolder(dir, home)
	if derr != nil {
		return "", derr, true
	}
	// listFolders(dir, {hidden: true}) runs first: its scandir errors win.
	if _, derr, ok := listFolders(dir, true, home); !ok || derr != nil {
		return "", derr, ok
	}
	out := filepath.Join(p, n)
	if err := os.Mkdir(out, 0o777); err != nil {
		e, ok := nodeFSError(err, "mkdir", out)
		return "", e, ok
	}
	return out, nil, true
}

func dirsHome() (string, bool) {
	if runtime.GOOS == "windows" {
		return "", false
	}
	home := os.Getenv("HOME")
	if home == "" || !utf8.ValidString(home) {
		return "", false // os.homedir() falls back to the passwd entry
	}
	return home, true
}

func (s *Service) listDirs(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	home, ok := dirsHome()
	if !ok {
		return httpx.ErrDefer
	}
	q, ok := query(r)
	if !ok {
		return httpx.ErrDefer
	}
	l, derr, ok := listFolders(q["path"], q["hidden"] == "true", home)
	if !ok {
		return httpx.ErrDefer
	}
	if derr != nil {
		derr.write(w, r)
		return nil
	}
	httpx.JSON(w, r, http.StatusOK, l.object())
	return nil
}

func (s *Service) makeDir(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	home, ok := dirsHome()
	if !ok {
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	if len(body) > 0 || over {
		if hasSurrogateEscape(body) || !utf8.Valid(body) {
			return httpx.ErrDefer
		}
		if o, ok = httpx.JSONBody(r, body, over); !ok {
			return httpx.ErrDefer
		}
	}
	// String(req.body?.x ?? ''): a string as it is; anything else but
	// null or missing is left to Node.
	field := func(k string) (string, bool) {
		switch v := o.Val(k).(type) {
		case nil:
			return "", true
		case string:
			return v, true
		}
		return "", false
	}
	dir, ok1 := field("path")
	name, ok2 := field("name")
	if !ok1 || !ok2 {
		return httpx.ErrDefer
	}
	p, derr, ok := makeFolder(dir, name, home)
	if !ok {
		return httpx.ErrDefer
	}
	if derr != nil {
		derr.write(w, r)
		return nil
	}
	out := jsonx.NewObject()
	out.Set("path", p)
	httpx.JSON(w, r, http.StatusOK, out)
	return nil
}
