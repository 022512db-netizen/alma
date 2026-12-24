package server

// g471_leadpull.go: what a lead needs to follow the pull requests of its
// threads (lead/pull.go): gh and git here, and Settings → Git's switch.

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/yetone/alma/server-go/internal/lead"
)

func (h *leadHost) Pull(ctx context.Context, url string, since int64) (*lead.Pull, bool) {
	if h.s.herdrSvc == nil {
		return nil, false
	}
	p, ok := h.s.herdrSvc.Pull(ctx, url, since)
	if p == nil {
		return nil, ok
	}
	return &lead.Pull{PR: p.PR, Number: p.Number, URL: p.URL, Title: p.Title, State: p.State, Draft: p.Draft, AutoMerge: p.AutoMerge,
		Checks: p.Checks, ChecksOver: p.ChecksOver, Failed: p.Failed, FailedAt: p.FailedAt, Head: p.Head, Created: p.Created}, true
}

func (h *leadHost) CommitsLanded(ctx context.Context, p *lead.Ref, shas []string, since int64) bool {
	if h.s.herdrSvc == nil {
		return false
	}
	return h.s.herdrSvc.CommitsLanded(ctx, h.folderOf(ctx, p), shas, since)
}

// FixCI is git.leadFixCI: on unless switched off.
func (h *leadHost) FixCI(ctx context.Context) bool {
	return leadFixCI(ctx, h.db())
}

func leadFixCI(ctx context.Context, db *sql.DB) bool {
	if db == nil {
		return false
	}
	var raw sql.NullString
	if db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw) != nil {
		return true
	}
	var v struct {
		Git *struct {
			LeadFixCI *bool `json:"leadFixCI"`
		} `json:"git"`
	}
	if json.Unmarshal([]byte(raw.String), &v) != nil || v.Git == nil || v.Git.LeadFixCI == nil {
		return true
	}
	return *v.Git.LeadFixCI
}
