// Package hooks is the Go port of the hooks routes in electron/server.ts:
// GET /api/hooks (getHooksConfig), PUT /api/hooks (updateHooksConfig),
// GET /api/hooks/path (getHooksConfigPath) and POST /api/hooks/reload
// (reloadHooks).
//
// hooksManager keeps the parsed config, the registered handlers and the
// file watcher in Node's memory, so it stays their single owner: GET and
// reload are answered by it through the bridge (/__alma_go/hooks), with
// the exact text its res.json would send. PUT validates here, writes
// hooks.json here (JSON.stringify(config, null, 2)), then has hooksManager
// apply the config it was given (saveConfig's reload step). POST
// /api/hooks/app-will-quit stays in Node: it runs plugin hooks.
//
// A body Go does not parse as express.json does (not application/json,
// malformed, an array, compressed, oversized, or carrying a \uD8xx–\uDFxx
// escape that jsonx would not keep), a failed write and an unreachable
// bridge defer to Node, which then does the whole request itself.
package hooks

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "hooks"

// ConfigPath is hooksManager.getConfigPath(): ~/.config/alma/hooks.json.
func ConfigPath() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	return filepath.Join(home, ".config", "alma", "hooks.json"), true
}

// Bridge is hooksManager in Node (nodebridge.Client.Hooks).
type Bridge func(ctx context.Context, op string, config any) (*nodebridge.Answer, error)

// Service serves the group.
type Service struct {
	Bridge Bridge
	// Path is ConfigPath; tests point it into a temp dir.
	Path func() (string, bool)
}

// Register adds the group's Go routes. With a nil Bridge only
// GET /api/hooks/path is served here.
func Register(r *router.Registry, s *Service) {
	if s.Path == nil {
		s.Path = ConfigPath
	}
	if s.Bridge != nil {
		r.Handle(http.MethodGet, "/api/hooks", Group, false, s.get)
		r.Handle(http.MethodPut, "/api/hooks", Group, true, s.put)
	}
	r.Handle(http.MethodGet, "/api/hooks/path", Group, false, s.path)
	if s.Bridge != nil {
		r.Handle(http.MethodPost, "/api/hooks/reload", Group, false, s.reload)
	}
}

func (s *Service) path(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	p, ok := s.Path()
	if !ok {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("path", p)
	httpx.JSON(w, r, 200, out)
	return nil
}

func (s *Service) send(w http.ResponseWriter, r *http.Request, op string, config any) error {
	a, err := s.Bridge(r.Context(), op, config)
	if err != nil {
		return httpx.ErrDefer
	}
	httpx.Send(w, r, a.Status, "application/json; charset=utf-8", []byte(a.Body))
	return nil
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	return s.send(w, r, "get", nil)
}

func (s *Service) reload(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	return s.send(w, r, "reload", nil)
}

func hasSurrogateEscape(body []byte) bool {
	s := strings.ToLower(string(body))
	for _, p := range []string{`\ud8`, `\ud9`, `\uda`, `\udb`, `\udc`, `\udd`, `\ude`, `\udf`} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func (s *Service) put(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	var config any
	if len(body) > 0 || over {
		if hasSurrogateEscape(body) {
			return httpx.ErrDefer
		}
		o, ok := httpx.JSONBody(r, body, over)
		if !ok {
			return httpx.ErrDefer
		}
		config = o.Val("config")
	}
	// !config || typeof config !== 'object' || Array.isArray(config)
	co, ok := jsonx.AsObject(config)
	if !ok {
		httpx.Error(w, r, 400, "config (object) is required")
		return nil
	}
	p, ok := s.Path()
	if !ok {
		return httpx.ErrDefer
	}
	// saveConfig: mkdir -p, then writeFileSync (mode 0o666 before umask).
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		return httpx.ErrDefer
	}
	if err := os.WriteFile(p, jsonx.MarshalIndent(co, "  "), 0o666); err != nil {
		// Node redoes the write and answers its own 500.
		return httpx.ErrDefer
	}
	return s.send(w, r, "apply", co)
}
