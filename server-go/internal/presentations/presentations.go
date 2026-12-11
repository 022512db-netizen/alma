// Package presentations ports POST /api/presentations/model and
// /api/presentations/preview (electron/server.ts getPresentationModel,
// previewPresentationFile): the validation ladder, the workspace lookup
// and the path checks run here, in Node's order and with its messages.
// The model route reads the presentation state and builds the element
// model here too (model.go, schema.go), deferring to Node's
// /__alma_go/presentations/model on any doubt; the PowerPoint renderer
// stays in Node behind /__alma_go/presentations/preview
// (electron/go-media-bridge.ts; server-go/PLAN.md "B32 design" §5).
package presentations

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodepath"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the routes' kill-switch name.
const Group = "presentations"

// Bridge is the Node side (nodebridge.Client.MediaCall).
type Bridge interface {
	MediaCall(ctx context.Context, op string, body *jsonx.Object) (*jsonx.Object, error)
}

// Service serves the group.
type Service struct {
	DB     func() *sql.DB // nil until the database is open
	Bridge Bridge
}

// Register adds the routes in Express order.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/presentations/preview", Group, true, s.preview)
	r.Handle(http.MethodPost, "/api/presentations/model", Group, true, s.model)
}

var errDefer = httpx.ErrDefer

// ready reports whether Go can answer at all. On Windows (G302) the paths
// are path.win32's: winResolve.
func (s *Service) ready() (*sql.DB, bool) {
	if s.Bridge == nil || s.DB == nil {
		return nil, false
	}
	db := s.DB()
	return db, db != nil
}

type workspace struct {
	path   string
	remote bool
}

// lookup is databaseService.getWorkspaceById: nil for none.
func lookup(ctx context.Context, db *sql.DB, id string) (*workspace, error) {
	var p, host sql.NullString
	err := db.QueryRowContext(ctx, `SELECT "path", "remote_host_id" FROM workspaces WHERE "id" = ?`, id).Scan(&p, &host)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil || !p.Valid {
		return nil, errDefer
	}
	return &workspace{path: p.String, remote: host.Valid && host.String != ""}, nil
}

// root is path.resolve(workspace.path); a relative path resolves against
// Node's cwd, which Go does not know.
func (w *workspace) root() (string, bool) {
	return resolveAbs(w.path)
}

// resolveAbs is path.resolve(p) for a path that needs no cwd.
func resolveAbs(p string) (string, bool) {
	if runtime.GOOS == "windows" {
		return winResolve(p)
	}
	if !filepath.IsAbs(p) {
		return "", false
	}
	return filepath.Clean(p), true
}

// resolveIn is path.resolve(root, p) for a root resolveAbs gave.
func resolveIn(root, p string) (string, bool) {
	if runtime.GOOS == "windows" {
		return winResolve(root, p)
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), true
	}
	return filepath.Join(root, p), true
}

// winResolve is path.win32.resolve where it needs no cwd, short of the
// \\?\ and \\.\ device paths, which path.win32.relative and the file
// system read their own ways. path.win32.relative compares
// case-insensitively, as filepath.Rel does there.
func winResolve(args ...string) (string, bool) {
	p, ok := nodepath.Win32Resolve(args...)
	if !ok || strings.HasPrefix(p, `\\?\`) || strings.HasPrefix(p, `\\.\`) {
		return "", false
	}
	return p, true
}

// outside is `relative.startsWith('..') || path.isAbsolute(relative)`
// for relative = path.relative(root, resolved), both absolute and clean.
func outside(root, resolved string) bool {
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return true
	}
	if rel == "." {
		rel = ""
	}
	return strings.HasPrefix(rel, "..") || filepath.IsAbs(rel)
}

// extIsPptx is `path.extname(p).toLowerCase() === '.pptx'`: extname is
// ” for a basename whose only dot leads it, and no non-ASCII character
// lowers into ".pptx".
func extIsPptx(p string) bool {
	base := filepath.Base(p)
	i := strings.LastIndexByte(base, '.')
	if i <= 0 {
		return false
	}
	return strings.EqualFold(base[i:], ".pptx") && isASCII(base[i:])
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// isInteger is Number.isInteger for a JSON value.
func isInteger(v any) (n float64, ok bool) {
	f, isNum := v.(float64)
	if !isNum || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return f, math.Trunc(f) == f
}

func (s *Service) model(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	db, ok := s.ready()
	if !ok {
		return errDefer
	}
	body, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		return errDefer
	}
	wsID, _ := body.Val("workspaceId").(string)
	if wsID == "" {
		httpx.Error(w, r, 400, "workspaceId is required")
		return nil
	}
	filePath, _ := body.Val("filePath").(string)
	if filePath == "" {
		httpx.Error(w, r, 400, "filePath is required")
		return nil
	}
	ctx := r.Context()
	ws, err := lookup(ctx, db, wsID)
	if err != nil {
		return err
	}
	if ws == nil {
		httpx.Error(w, r, 404, "Workspace not found")
		return nil
	}
	if ws.remote {
		out := jsonx.NewObject()
		out.Set("presentation", nil)
		httpx.JSON(w, r, 200, out)
		return nil
	}
	root, ok := ws.root()
	if !ok {
		return errDefer
	}
	external := jsonx.Truthy(body.Val("isExternal"))
	var resolved string
	if external {
		if !nodepath.IsAbs(filePath) {
			httpx.Error(w, r, 400, "External presentation path must be absolute")
			return nil
		}
		if resolved, ok = resolveAbs(filePath); !ok {
			return errDefer
		}
	} else {
		if resolved, ok = resolveIn(root, filePath); !ok {
			return errDefer
		}
		if outside(root, resolved) {
			httpx.Error(w, r, 403, "Access denied")
			return nil
		}
	}
	if os.Getenv(ModelEnv) != "1" {
		if p, ok := localModel(root, resolved, body.Val("presentationId")); ok {
			out := jsonx.NewObject()
			out.Set("presentation", p)
			httpx.JSON(w, r, 200, out)
			return nil
		}
	}
	req := jsonx.NewObject()
	req.Set("workspaceRoot", root)
	req.Set("resolvedPath", resolved)
	if v, has := body.Get("presentationId"); has {
		req.Set("presentationId", v)
	}
	// Node's lookup is not tied to the request: a hang-up does not stop it.
	ans, err := s.Bridge.MediaCall(context.WithoutCancel(ctx), "presentations/model", req)
	if err != nil {
		return errDefer
	}
	if ans.Has("error") {
		msg, _ := ans.Val("error").(string)
		httpx.Error(w, r, 500, "Failed to load presentation model: "+msg)
		return nil
	}
	out := jsonx.NewObject()
	out.Set("presentation", ans.Val("presentation"))
	httpx.JSON(w, r, 200, out)
	return nil
}

// utf16Len is a JS string's length.
func utf16Len(s string) int {
	n := 0
	for _, c := range s {
		n += utf16.RuneLen(c)
	}
	return n
}

func (s *Service) preview(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	db, ok := s.ready()
	if !ok {
		return errDefer
	}
	body, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		return errDefer
	}
	filePath, _ := body.Val("filePath").(string)
	if filePath == "" {
		httpx.Error(w, r, 400, "filePath is required")
		return nil
	}
	if v, has := body.Get("slideIndex"); has {
		n, isInt := isInteger(v)
		if !isInt || n < 0 {
			httpx.Error(w, r, 400, "slideIndex must be a non-negative integer")
			return nil
		}
	}
	if v, has := body.Get("previewSessionId"); has {
		sid, isStr := v.(string)
		if !isStr || utf16Len(sid) > 200 {
			httpx.Error(w, r, 400, "previewSessionId must be a string no longer than 200 characters")
			return nil
		}
	}
	var resolved string
	if jsonx.Truthy(body.Val("isExternal")) {
		if !nodepath.IsAbs(filePath) {
			httpx.Error(w, r, 400, "External presentation path must be absolute")
			return nil
		}
		if resolved, ok = resolveAbs(filePath); !ok {
			return errDefer
		}
	} else {
		wsv := body.Val("workspaceId")
		if !jsonx.Truthy(wsv) {
			httpx.Error(w, r, 400, "workspaceId is required")
			return nil
		}
		wsID, isStr := wsv.(string)
		if !isStr {
			return errDefer // getWorkspaceById(<non-string>): SQLite's coercions
		}
		ws, err := lookup(r.Context(), db, wsID)
		if err != nil {
			return err
		}
		if ws == nil {
			httpx.Error(w, r, 404, "Workspace not found")
			return nil
		}
		if ws.remote {
			httpx.Error(w, r, 422, "Authoritative PowerPoint preview is not available for remote workspaces yet")
			return nil
		}
		root, ok := ws.root()
		if !ok {
			return errDefer
		}
		if resolved, ok = resolveIn(root, filePath); !ok {
			return errDefer
		}
		if outside(root, resolved) {
			httpx.Error(w, r, 403, "Access denied")
			return nil
		}
	}
	if !extIsPptx(resolved) {
		httpx.Error(w, r, 400, "Only .pptx files can be previewed")
		return nil
	}
	if !exists(resolved) {
		httpx.Error(w, r, 404, "File not found")
		return nil
	}
	req := jsonx.NewObject()
	req.Set("presentationPath", resolved)
	if v, has := body.Get("slideIndex"); has {
		req.Set("slideIndex", v)
	}
	if v, has := body.Get("previewSessionId"); has {
		req.Set("previewSessionId", v)
	}
	// A hang-up closes the bridge request, which aborts the render in Node
	// as Node's own res 'close' handler does.
	ans, err := s.Bridge.MediaCall(r.Context(), "presentations/preview", req)
	if err != nil {
		if r.Context().Err() != nil {
			return nil // the client is gone: Node writes nothing either
		}
		return errDefer
	}
	if res, ok := jsonx.AsObject(ans.Val("result")); ok {
		httpx.JSON(w, r, 200, res)
		return nil
	}
	e, ok := jsonx.AsObject(ans.Val("error"))
	if !ok {
		return errDefer
	}
	name, _ := e.Val("name").(string)
	msg, _ := e.Val("message").(string)
	status, text := previewStatus(name, msg)
	httpx.Error(w, r, status, text)
	return nil
}

// previewStatus is previewPresentationFile's catch.
func previewStatus(name, msg string) (int, string) {
	switch {
	case name == "AbortError":
		return 409, msg
	case strings.Contains(msg, "too large") || strings.Contains(msg, "too many slides"):
		return 413, msg
	case strings.Contains(msg, "renderer is unavailable"):
		return 503, msg
	case strings.Contains(msg, "exceeded") || strings.Contains(msg, "terminated"):
		return 504, msg
	}
	return 500, "Failed to render presentation preview: " + msg
}
