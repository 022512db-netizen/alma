// Package localembed is the Go port of the local embedding model routes
// (getLocalEmbeddingModels, deleteLocalEmbeddingModel and
// downloadLocalEmbeddingModel in electron/server.ts;
// electron/local-embedding-service.ts).
//
// B81: Go owns the curated catalog, the download state on disk
// (<userData>/embedding-models) and deleting a model's cache. The models
// themselves run in Node's worker, so a delete first asks Node to release a
// resident copy (op "unload"), and a download is started there (op
// "download") once Go has checked the body. GET /api/local-embeddings/progress
// stays in Node: it is the worker's live state. G461: Go fetches and loads
// a model it runs while the Node child holds nothing (the server answers
// the progress while that state is Go's).
//
// Left to Node: a body express reads differently (no body or not JSON, lone
// surrogates, compressed, over the limit), a modelId that is truthy but not a
// string, and a path parameter that does not decode.
package localembed

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "local-embeddings"

// Bridge runs a Node op (nodebridge.Client.LocalEmbeddings).
type Bridge func(ctx context.Context, op, id string) error

// Model is one LocalModelInfo.
type Model struct {
	ID, Name, HuggingfaceID string
	Dimensions              int
	SizeLabel, Description  string
}

// Models is AVAILABLE_LOCAL_MODELS, in order.
var Models = []Model{
	{"all-MiniLM-L6-v2", "MiniLM L6 v2", "Xenova/all-MiniLM-L6-v2", 384, "~23 MB", "Fast and lightweight. Good for general use."},
	{"bge-small-en-v1.5", "BGE Small EN v1.5", "Xenova/bge-small-en-v1.5", 384, "~33 MB", "High quality English embeddings."},
	{"multilingual-e5-small", "Multilingual E5 Small", "Xenova/multilingual-e5-small", 384, "~118 MB", "Multilingual support (100+ languages)."},
	{"paraphrase-multilingual-MiniLM-L12-v2", "Paraphrase Multilingual MiniLM", "Xenova/paraphrase-multilingual-MiniLM-L12-v2", 384, "~118 MB", "Good multilingual semantic similarity."},
}

// Resolve is resolveModel: a short id or a HuggingFace id.
func Resolve(id string) (Model, bool) {
	for _, m := range Models {
		if m.ID == id || m.HuggingfaceID == id {
			return m, true
		}
	}
	return Model{}, false
}

// Service serves the group.
type Service struct {
	DataDir string
	Bridge  Bridge
	Runner  *Runner // the models Go runs (G263); nil: none
}

// CacheDir is the service's cacheDir.
func (s *Service) CacheDir() string { return filepath.Join(s.DataDir, "embedding-models") }

// dirs are the two cache layouts transformers.js may use for hfID.
func (s *Service) dirs(hfID string) []string {
	return []string{
		filepath.Join(s.CacheDir(), filepath.FromSlash(hfID)),
		filepath.Join(s.CacheDir(), "models--"+strings.Replace(hfID, "/", "--", 1)),
	}
}

// Downloaded is isModelDownloaded for a catalog model (fs.existsSync).
func (s *Service) Downloaded(m Model) bool {
	for _, d := range s.dirs(m.HuggingfaceID) {
		if _, err := os.Stat(d); err == nil {
			return true
		}
	}
	return false
}

// Register adds the group's routes. With a nil bridge only the list is Go's.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/local-embeddings/models", Group, false, s.list)
	if s.Bridge != nil {
		r.Handle(http.MethodDelete, "/api/local-embeddings/models/:modelId", Group, false, s.delete)
		r.Handle(http.MethodPost, "/api/local-embeddings/download", Group, true, s.download)
	}
}

func errJSON(w http.ResponseWriter, r *http.Request, status int, msg string) {
	o := jsonx.NewObject()
	o.Set("error", msg)
	httpx.JSON(w, r, status, o)
}

// GET /api/local-embeddings/models
func (s *Service) list(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	models := make([]any, len(Models))
	for i, m := range Models {
		o := jsonx.NewObject()
		o.Set("id", m.ID)
		o.Set("name", m.Name)
		o.Set("huggingfaceId", m.HuggingfaceID)
		o.Set("dimensions", float64(m.Dimensions))
		o.Set("sizeLabel", m.SizeLabel)
		o.Set("description", m.Description)
		o.Set("downloaded", s.Downloaded(m))
		models[i] = o
	}
	o := jsonx.NewObject()
	o.Set("models", models)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// DELETE /api/local-embeddings/models/:modelId
func (s *Service) delete(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "modelId")
	m, ok := Resolve(id)
	if !ok {
		errJSON(w, r, http.StatusNotFound, "Unknown model: "+id)
		return nil
	}
	if err := s.Bridge(r.Context(), "unload", m.HuggingfaceID); err != nil {
		if r.Context().Err() != nil {
			return nil
		}
		return httpx.ErrDefer
	}
	s.Runner.Release(m.HuggingfaceID)
	for _, d := range s.dirs(m.HuggingfaceID) {
		// rmSync(dir, {recursive, force}) after existsSync: a missing
		// directory is not an error.
		if err := os.RemoveAll(d); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return httpx.ErrDefer // Node retries the same delete and reports its own error
		}
	}
	o := jsonx.NewObject()
	o.Set("success", true)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// POST /api/local-embeddings/download
func (s *Service) download(w http.ResponseWriter, r *http.Request, raw []byte, over bool) error {
	if hasSurrogateEscape(raw) || !utf8.Valid(raw) {
		return httpx.ErrDefer
	}
	b, ok := httpx.JSONBody(r, raw, over)
	if !ok {
		return httpx.ErrDefer
	}
	v := b.Val("modelId")
	if !jsonx.Truthy(v) {
		errJSON(w, r, http.StatusBadRequest, "modelId is required")
		return nil
	}
	id, ok := v.(string)
	if !ok {
		return httpx.ErrDefer // loadModel(5) and the like: Node's own behaviour
	}
	if s.Runner.StartLoad(id) { // G461: Go fetches and loads it
		o := jsonx.NewObject()
		o.Set("success", true)
		o.Set("message", "Download started")
		httpx.JSON(w, r, http.StatusOK, o)
		return nil
	}
	if err := s.Bridge(r.Context(), "download", id); err != nil {
		if r.Context().Err() != nil {
			return nil
		}
		return httpx.ErrDefer
	}
	o := jsonx.NewObject()
	o.Set("success", true)
	o.Set("message", "Download started")
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

func hasSurrogateEscape(b []byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] == '\\' && b[i+1] == 'u' && (b[i+2] == 'd' || b[i+2] == 'D') {
			switch b[i+3] {
			case '8', '9', 'a', 'b', 'c', 'd', 'e', 'f', 'A', 'B', 'C', 'D', 'E', 'F':
				return true
			}
		}
	}
	return false
}
