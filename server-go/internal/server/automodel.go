package server

// G27 slice 5: resolveAutomatedTurnModel (electron/server.ts, Node
// 65da901a6) and pickAutomatedTurnModel (electron/automated-turn-model.ts)
// for a turn nobody picked a model for, read while Node is idle: the
// thread's model, chat.defaultModel, the recent threads' models, the first
// enabled model; "usable" is enabled (a database provider's enabled model)
// and inside the project's model boundary. A plugin may register a
// provider whose models Node would list too: that pick is Node's.

import (
	"context"
	"database/sql"
	"log"
	"strings"

	"github.com/yetone/alma/server-go/internal/botlane"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/settings"
)

// autoModelInputs are pickAutomatedTurnModel's inputs, read.
type autoModelInputs struct {
	threadModel, defaultModel any // as read (nil: absent)
	recent                    func() ([]string, error)
	enabled                   []string
	resolveUnprefixed         func(id string) (string, error)
	allowed                   []string // the boundary's list (nil: any)
}

// pickAutoModel is pickAutomatedTurnModel. model "" = null; why != "":
// a read failed.
func pickAutoModel(in autoModelInputs) (model, source, why string) {
	set := map[string]bool{}
	for _, m := range in.enabled {
		set[m] = true
	}
	isAllowed := func(m string) bool {
		if len(in.allowed) == 0 {
			return true
		}
		for _, a := range in.allowed {
			if a == m {
				return true
			}
		}
		return false
	}
	usable := func(m string) bool { return m != "" && set[m] && isAllowed(m) }
	textModel := func(m string) bool { return !settings.IsImageOnlyModelName(m[strings.Index(m, ":")+1:]) }
	normalize := func(raw any) (string, string) {
		s, ok := raw.(string)
		if !ok {
			return "", ""
		}
		t := jsonx.TrimJS(s)
		if t == "" {
			return "", ""
		}
		if strings.Contains(t, ":") {
			return t, ""
		}
		r, err := in.resolveUnprefixed(t)
		if err != nil {
			return "", "unprefixed model: " + err.Error()
		}
		return r, ""
	}
	thread, why := normalize(in.threadModel)
	if why != "" {
		return "", "", why
	}
	if usable(thread) {
		return thread, "thread", ""
	}
	def, why := normalize(in.defaultModel)
	if why != "" {
		return "", "", why
	}
	if usable(def) {
		return def, "default", ""
	}
	recent, err := in.recent()
	if err != nil {
		return "", "", "recent thread models: " + err.Error()
	}
	for _, raw := range recent {
		r, why := normalize(raw)
		if why != "" {
			return "", "", why
		}
		if usable(r) && textModel(r) {
			return r, "recent-thread", ""
		}
	}
	for _, m := range in.enabled {
		if usable(m) && textModel(m) {
			return m, "first-enabled", ""
		}
	}
	// thread ?? def ?? threadModel?.trim() ?? defaultModel?.trim()
	fallback := thread
	if fallback == "" {
		fallback = def
	}
	if fallback == "" {
		for _, v := range []any{in.threadModel, in.defaultModel} {
			if s, ok := v.(string); ok {
				fallback = jsonx.TrimJS(s)
				break
			}
		}
	}
	if fallback != "" && isAllowed(fallback) {
		return fallback, "unverified", ""
	}
	return "", "", ""
}

// automatedTurnModel is resolveAutomatedTurnModel(threadId, logTag,
// preferred) on Go's reads; why != "": Node picks (a value or a read this
// port leaves to it).
func (s *Server) automatedTurnModel(ctx context.Context, db *sql.DB, threadID, logTag, preferred string, threadModel any) (string, string) {
	if s.Settings == nil || s.Workspaces == nil {
		return "", "no settings or workspaces service"
	}
	in := autoModelInputs{threadModel: threadModel}
	if preferred != "" {
		in.threadModel = preferred
	}
	switch in.threadModel.(type) {
	case nil, string:
	default:
		return "", "thread model not a string"
	}
	// JSON.parse(settingsRow.settingsData)?.chat?.defaultModel; a failed
	// read is undefined.
	if st, err := s.Settings.Stored(ctx); err == nil && st != nil {
		if chat, ok := st.Val("chat").(*jsonx.Object); ok {
			in.defaultModel = chat.Val("defaultModel")
		}
	}
	switch in.defaultModel.(type) {
	case nil, string:
	default:
		return "", "chat.defaultModel not a string"
	}
	enabled, why := enabledModelStrings(ctx, db)
	if why != "" {
		return "", why
	}
	in.enabled = append(enabled, s.pluginModelStrings(ctx)...)
	in.resolveUnprefixed = func(id string) (string, error) { return resolveUnprefixedModel(ctx, db, id) }
	in.recent = func() ([]string, error) { return recentThreadModels(ctx, db, threadID, 5) }
	if _, allowed, err := s.Workspaces.ModelsBoundary(ctx, threadID); err != nil {
		return "", "model boundary: " + err.Error()
	} else {
		in.allowed = allowed
	}
	model, source, why := pickAutoModel(in)
	if why != "" {
		return "", why
	}
	if model != "" && source != "thread" {
		log.Printf("[%s] thread %s has no usable model; using %s (%s)", logTag, threadID, model, source)
	}
	return model, ""
}

// enabledModelStrings is listEnabledModelStrings' database half: each
// enabled provider (newest first), its enabled models as provider:model.
func enabledModelStrings(ctx context.Context, db *sql.DB) ([]string, string) {
	rows, err := db.QueryContext(ctx, `SELECT "id", "enabled", "models" FROM "providers" ORDER BY "created_at" DESC`)
	if err != nil {
		return nil, "providers: " + err.Error()
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		var enabled sql.NullInt64
		var models sql.NullString
		if err := rows.Scan(&id, &enabled, &models); err != nil {
			return nil, "providers: " + err.Error()
		}
		if !enabled.Valid || enabled.Int64 == 0 {
			continue
		}
		if !models.Valid {
			continue // (provider.models || [])
		}
		v, err := jsonx.Parse([]byte(models.String))
		if err != nil {
			return nil, "provider models not JSON"
		}
		list, _ := v.([]any)
		if v != nil && list == nil {
			return nil, "provider models not an array"
		}
		for _, m := range list {
			mid, _ := m.(string)
			if o, ok := m.(*jsonx.Object); ok {
				mid, _ = o.Val("id").(string)
			}
			if mid != "" {
				out = append(out, id+":"+mid)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, "providers: " + err.Error()
	}
	return out, ""
}

// pluginModelStrings is listEnabledModelStrings' plugin half: each signed-in
// (or no-auth) plugin provider's enabled models as provider:model, from the
// same list GET /api/models shows. Node only warns when it cannot list them,
// so a failed read is none, not a refusal.
func (s *Server) pluginModelStrings(ctx context.Context) []string {
	if s.Bridge == nil {
		return nil
	}
	list, err := s.Bridge.PluginModels(ctx)
	if err != nil {
		log.Printf("[Models] listing plugin provider models failed: %v", err)
		return nil
	}
	var out []string
	for _, e := range list {
		o, ok := e.(*jsonx.Object)
		if !ok {
			continue
		}
		pid, _ := o.Val("providerId").(string)
		mid, _ := o.Val("id").(string)
		if pid != "" && mid != "" {
			out = append(out, pid+":"+mid)
		}
	}
	return out
}

// resolveUnprefixedModel is Node's resolveUnprefixedModel ("" = null).
func resolveUnprefixedModel(ctx context.Context, db *sql.DB, modelID string) (string, error) {
	var id string
	err := db.QueryRowContext(ctx, `SELECT id FROM providers
		WHERE enabled = 1 AND api_key != '' AND api_key != 'dummy'
		AND (models LIKE ? OR available_models LIKE ?)
		LIMIT 1`, "%"+modelID+"%", "%"+modelID+"%").Scan(&id)
	switch {
	case err == sql.ErrNoRows:
		return "", nil
	case err != nil:
		return "", err
	}
	return id + ":" + modelID, nil
}

// recentThreadModels is getRecentThreadModels(exclude, limit).
func recentThreadModels(ctx context.Context, db *sql.DB, exclude string, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT model, MAX(updated_at) AS last_used FROM chat_threads
		WHERE model IS NOT NULL AND model != '' AND id != ? AND prompt_app_id IS NULL
		  AND COALESCE(CASE WHEN json_valid(metadata) THEN json_extract(metadata, '$.teamChannel') END, 0) != 1
		  AND `+botlane.NotLane("")+`
		GROUP BY model ORDER BY last_used DESC LIMIT ?`, exclude, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		var last any
		if err := rows.Scan(&m, &last); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
