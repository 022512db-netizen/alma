// Package support is the Go port of electron/support: the 零权限客服
// sessions and their streaming chat (B75, session.go, with the defense
// rules and the offline triage engine), and GET /api/support/exports/:kind
// (supportService.buildExport): the read-only context exports the support
// chat offers to attach.
//
// Go answers an unknown kind (400) and the two exports read from the
// rearview ledger, errors and rearview, through the rearview bridge
// (which flushes Node's queue first, as readEntries does). version needs
// Electron's app.getVersion() and process.versions, and tasks reads the
// task manager's memory; both defer to Node.
package support

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/rearview"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the kill-switch name.
const Group = "support"

// Service serves the routes.
type Service struct {
	// Rearview is the rearview ledger's state after Node's flush.
	Rearview *rearview.Service
	// DB is the app database (settings, providers).
	DB func() *sql.DB
	// Models builds the default model for a session's turns.
	Models Models
	// Chain marks a session's rearview chain (go-bridge(rearview-chain)).
	Chain func(ctx context.Context, op, key, root, waypoint, mark string) error
	// Now and Internal are test hooks.
	Now      func() time.Time
	Internal ai.Internal

	sessions
}

// Register adds the group's Go routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/support/exports/:kind", Group, false, s.export)
	s.registerSessions(r)
}

// field is `${e[k]}` for a ledger entry.
func field(e *jsonx.Object, k string) (string, error) {
	v, ok := e.Get(k)
	if !ok {
		return "undefined", nil
	}
	switch v.(type) {
	case *jsonx.Object, []any:
		return "", httpx.ErrDefer
	}
	return jsonx.ToString(v), nil
}

func lines(entries []*jsonx.Object) (string, error) {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		var parts [3]string
		for i, k := range []string{"t", "c", "m"} {
			p, err := field(e, k)
			if err != nil {
				return "", err
			}
			parts[i] = p
		}
		out = append(out, strings.Join(parts[:], " "))
	}
	return strings.Join(out, "\n"), nil
}

func (s *Service) export(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	kind := router.Param(r, "kind")
	var title, empty string
	var limit float64
	switch kind {
	case "version", "tasks":
		return httpx.ErrDefer
	case "errors":
		title, empty, limit = "错误摘要（异常足迹）", "（最近 500 条足迹中没有异常 — 问题可能不在已覆盖的系统边界上）", 500
	case "rearview":
		title, empty, limit = "倒后镜片段（最近 30 条）", "（倒后镜为空）", 30
	default:
		httpx.Error(w, r, http.StatusBadRequest, "unknown export kind")
		return nil
	}
	entries, err := s.Rearview.Entries(r, limit)
	if err != nil {
		return err
	}
	if kind == "errors" {
		var abnormal []*jsonx.Object
		for _, e := range entries {
			if e.Val("m") != "✓" {
				abnormal = append(abnormal, e)
				if len(abnormal) == 20 {
					break
				}
			}
		}
		entries = abnormal
	}
	text := empty
	if len(entries) > 0 {
		if text, err = lines(entries); err != nil {
			return err
		}
	}
	o := jsonx.NewObject()
	o.Set("title", title)
	o.Set("text", text)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
