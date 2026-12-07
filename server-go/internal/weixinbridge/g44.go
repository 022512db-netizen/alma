package weixinbridge

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G44: the brain's thread and settings calls into Node's WeixinBridge
// (goBridgeCall) are answered in Go:
//
//	threads  workspace (getWorkspaceIdForChannel), create-thread,
//	         update-thread (databaseService)
//	model    model-choices (listModelPickerProviders, while Node's plugin
//	         provider registry is empty: the database providers are then
//	         all it lists), set-model (weixin.defaultModel)
//
// Anything Go does not read the way Node does is still Node's call. Each
// group has a kill switch (ALMA_NODE_WX_THREADS=1, ALMA_NODE_WX_MODEL=1),
// and both stay Node's while the channel is (ALMA_NODE_CHANNEL_WEIXIN=1,
// ALMA_NODE_GEN_OWNER / _REGISTRY).
const (
	EnvNodeThreads = "ALMA_NODE_WX_THREADS"
	EnvNodeModel   = "ALMA_NODE_WX_MODEL"
)

func nodeChannel() bool {
	return os.Getenv("ALMA_NODE_CHANNEL_WEIXIN") == "1" || os.Getenv("ALMA_NODE_GEN_OWNER") == "1" || os.Getenv("ALMA_NODE_GEN_REGISTRY") == "1"
}

func inGo(env string) bool { return !nodeChannel() && os.Getenv(env) != "1" }

func (b *Bot) opCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(b.ctx, 30*time.Second)
}

// goWorkspace is the 'workspace' call in Go; ok false: Node's.
func (b *Bot) goWorkspace(conversationID string) (string, bool) {
	if !inGo(EnvNodeThreads) {
		return "", false
	}
	db, err := b.db()
	if err != nil {
		return "", false
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	id, err := chanops.Workspace(ctx, db, b.settings(), b.s.cfg.DataDir, platform, conversationID)
	return id, err == nil
}

// goCreateThread is the 'create-thread' call in Go; chanops.ErrNode: Node's.
func (b *Bot) goCreateThread(title string, model, workspaceID, parentThreadID any) (string, error) {
	if !inGo(EnvNodeThreads) {
		return "", chanops.ErrNode
	}
	db, err := b.db()
	if err != nil {
		return "", chanops.ErrNode
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	return chanops.CreateThread(ctx, db, title, model, workspaceID, parentThreadID)
}

// goUpdateThread is the 'update-thread' call in Go, for one string field
// (the brain's calls set one); anything else, or chanops.ErrNode: Node's.
func (b *Bot) goUpdateThread(threadID string, title, workspaceID any) error {
	if !inGo(EnvNodeThreads) {
		return chanops.ErrNode
	}
	key, value := "", ""
	switch t, w := title, workspaceID; {
	case w == nil:
		s, ok := t.(string)
		if !ok {
			return chanops.ErrNode
		}
		key, value = "title", s
	case t == nil:
		s, ok := w.(string)
		if !ok {
			return chanops.ErrNode
		}
		key, value = "workspaceId", s
	default:
		return chanops.ErrNode
	}
	db, err := b.db()
	if err != nil {
		return chanops.ErrNode
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	return chanops.UpdateThread(ctx, db, threadID, key, value)
}

// errModelNode: Node is to answer this call.
var errModelNode = errors.New("model: Node's")

func (b *Bot) modelInGo() bool {
	cfg := b.s.cfg
	return inGo(EnvNodeModel) && cfg.DB != nil && cfg.PluginsEmpty != nil && cfg.PluginsEmpty()
}

// goModelChoices is the 'model-choices' call: every enabled database
// provider's models (newest provider first) as provider:model.
func (b *Bot) goModelChoices() ([]string, error) {
	if !b.modelInGo() {
		return nil, errModelNode
	}
	db, err := b.db()
	if err != nil {
		return nil, errModelNode
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT id, models FROM providers WHERE enabled = 1 ORDER BY created_at DESC`)
	if err != nil {
		return nil, errModelNode
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		var models sql.NullString
		if rows.Scan(&id, &models) != nil {
			return nil, errModelNode
		}
		ms, ok := providerModels(models)
		if !ok {
			return nil, errModelNode
		}
		for _, m := range ms {
			out = append(out, id+":"+m)
		}
	}
	if rows.Err() != nil {
		return nil, errModelNode
	}
	return out, nil
}

// providerModels is parseDbProviderModels over drizzle's json column; ok
// false for a value Go would read otherwise.
func providerModels(text sql.NullString) ([]string, bool) {
	if !text.Valid {
		return []string{}, true
	}
	v, err := jsonx.Parse([]byte(text.String))
	if err != nil {
		return nil, false // drizzle's JSON.parse throws
	}
	if s, isStr := v.(string); isStr {
		if v, err = jsonx.Parse([]byte(s)); err != nil {
			return []string{}, true // the catch: []
		}
		if _, isArr := v.([]any); !isArr {
			return nil, false
		}
	}
	a, isArr := v.([]any)
	if !isArr {
		return []string{}, true
	}
	out := make([]string, 0, len(a))
	for _, m := range a {
		s, isStr := m.(string)
		if !isStr {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// goSetModel is the 'set-model' call: weixin.defaultModel, written under
// the settings lock (no broadcast, as saveSettings).
func (b *Bot) goSetModel(picked string) error {
	cfg := b.s.cfg
	if !inGo(EnvNodeModel) || cfg.MutateSettings == nil {
		return errModelNode
	}
	ctx, cancel := b.opCtx()
	defer cancel()
	bad := errors.New("primitive")
	err := cfg.MutateSettings(ctx, func(s *jsonx.Object) error {
		wx := s.Val("weixin")
		if _, isArr := wx.([]any); isArr {
			return nil // a property on an array: JSON.stringify drops it
		}
		if !jsonx.Truthy(wx) {
			wx = jsonx.NewObject()
			s.Set("weixin", wx)
		}
		o, ok := jsonx.AsObject(wx)
		if !ok || o == nil {
			return bad // a property set on a primitive throws (strict mode)
		}
		o.Set("defaultModel", picked)
		return nil
	})
	if err != nil {
		return errModelNode
	}
	return nil
}
