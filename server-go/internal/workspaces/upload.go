package workspaces

// G161: POST /api/workspaces/:id/files-upload, uploadWorkspaceFile in
// electron/server.ts: the request's bytes written to ?path= in the
// workspace, its folders too. unique=1 keeps a file already there and
// writes "name 2.ext" instead (Finder's rule). A remote workspace's file
// goes through its host's daemon (G385).

import (
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
)

func (s *Service) upload(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	db := s.db()
	if db == nil {
		return errDefer
	}
	data, ok := uploadBytes(r, raw, over)
	if !ok {
		return errDefer
	}
	q, ok := query(r)
	if !ok {
		return errDefer
	}
	rel, _, _ := qone(q, "path")
	if rel == "" {
		httpx.Error(w, r, 400, "File path is required")
		return nil
	}
	ws, err := s.lookup(w, r, db)
	if err != nil || ws == nil {
		return err
	}
	if host := ws.RemoteHostID(); host != "" {
		u, _, _ := qone(q, "unique")
		return s.remoteUpload(w, r, ws, host, rel, u == "1", data)
	}
	root := ws.Path()
	resolve := func(p string) (string, bool, bool) {
		full, inside, unsure := containedPath(root, p, false, followAll)
		if unsure || !inside {
			return "", inside, unsure
		}
		if isRoot(root, full) {
			return "", false, false // the workspace itself
		}
		return full, true, false
	}
	target := rel
	if u, _, _ := qone(q, "unique"); u == "1" {
		exists := func(p string) (bool, bool) {
			full, inside, unsure := resolve(p)
			if unsure {
				return false, false
			}
			if !inside {
				return false, true
			}
			_, err := os.Stat(full)
			return err == nil, true
		}
		name, ok, err := freeUploadName(rel, exists)
		if !ok {
			return errDefer
		}
		if err != nil {
			httpx.Error(w, r, 500, "Failed to upload file: "+err.Error())
			return nil
		}
		target = name
	}
	full, inside, unsure := resolve(target)
	if unsure {
		return errDefer
	}
	if !inside {
		httpx.Error(w, r, 403, "Access denied: path traversal detected")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
		httpx.Error(w, r, 500, "Failed to upload file: "+nodeErr(err, "mkdir", filepath.Dir(full)))
		return nil
	}
	if err := os.WriteFile(full, data, 0o666); err != nil {
		httpx.Error(w, r, 500, "Failed to upload file: "+nodeErr(err, "open", full))
		return nil
	}
	InvalidateTreeCache(root)
	httpx.JSON(w, r, 200, obj("success", true, "path", target, "bytes", len(data)))
	return nil
}

// uploadBytes is req.body behind express.raw({type: () => true}): the
// bytes, empty when there are none. ok=false leaves the request to Node:
// a body over Go's limit (Node takes 100 MB), a compressed or untyped
// one, or one the global JSON or form parser reads first.
func uploadBytes(r *http.Request, raw []byte, over bool) ([]byte, bool) {
	if over || r.Header.Get("Content-Encoding") != "" {
		return nil, false
	}
	if len(raw) == 0 {
		return []byte{}, true
	}
	ct := r.Header.Get("Content-Type")
	if ct == "" {
		return nil, false // whether a type-less body is read is the parser's call
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil || mt == "application/json" || mt == "application/x-www-form-urlencoded" || strings.HasSuffix(mt, "+json") {
		return nil, false
	}
	return raw, true
}

// freeUploadName is pathContainment.ts' freeUploadName: rel, or the first
// "stem n.ext" (n from 2) that is free. ok=false where exists could not
// tell.
func freeUploadName(rel string, exists func(string) (bool, bool)) (string, bool, error) {
	there, ok := exists(rel)
	if !ok {
		return "", false, nil
	}
	if !there {
		return rel, true, nil
	}
	dir, base := "", rel
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		dir, base = rel[:i+1], rel[i+1:]
	}
	stem, ext := base, ""
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		stem, ext = base[:i], base[i:]
	}
	for n := 2; n < 1000; n++ {
		c := fmt.Sprintf("%s%s %d%s", dir, stem, n, ext)
		there, ok := exists(c)
		if !ok {
			return "", false, nil
		}
		if !there {
			return c, true, nil
		}
	}
	return "", true, fmt.Errorf("No free name for %s", rel)
}

// remoteUpload is uploadWorkspaceFile for a remote workspace (G385): the
// free name found with the daemon's stat (any failure counts as free, as
// Node's), then writeFile with mkdirp.
func (s *Service) remoteUpload(w http.ResponseWriter, r *http.Request, ws *workspace, host, rel string, unique bool, data []byte) error {
	if !s.remoteWritable(ws) {
		return httpx.DeferBecause("remote workspace file")
	}
	ctx := r.Context()
	target := rel
	if unique {
		exists := func(p string) (bool, bool) {
			full, ok := remoteEntry(ws.Path(), p, false)
			if !ok {
				return false, true
			}
			_, err := s.RemoteCall(ctx, host, "stat", map[string]any{"path": full}, 60*time.Second)
			return err == nil, true
		}
		name, _, err := freeUploadName(rel, exists)
		if err != nil {
			httpx.Error(w, r, 500, "Failed to upload file: "+err.Error())
			return nil
		}
		target = name
	}
	full, ok := remoteEntry(ws.Path(), target, false)
	if !ok {
		httpx.Error(w, r, 403, "Access denied: path traversal detected")
		return nil
	}
	params := map[string]any{"path": full, "b64": base64.StdEncoding.EncodeToString(data), "mkdirp": true}
	if _, err := s.RemoteCall(ctx, host, "writeFile", params, 60*time.Second); err != nil {
		return remoteFail(w, r, err, "Failed to upload file: ", nil)
	}
	httpx.JSON(w, r, 200, obj("success", true, "path", target, "bytes", len(data)))
	return nil
}
