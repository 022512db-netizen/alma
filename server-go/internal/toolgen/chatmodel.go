package toolgen

import (
	"context"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

// ChatModel is the model memory's own requests use when no tool model is
// set and none can be detected (only custom providers): the one that wrote
// messageID, else threadID's, else Settings' model for new chats, else,
// with no chat named, the one of the chat last used. ok is false when none
// of them can be asked from here: its provider is gone or off, or it is an
// agent (ACP) or a plugin, not a model (Discord: fan).
func (s *Service) ChatModel(ctx context.Context, threadID, messageID string) (providerID, modelID string, ok bool) {
	db := s.DB()
	if db == nil {
		return "", "", false
	}
	usable := func(model string) bool {
		pid, mid, valid := embeddings.ParseModelString(model)
		if !valid {
			return false
		}
		if m, err := s.Model(ctx, pid, mid, Usage{}); err != nil || m == nil {
			return false
		}
		providerID, modelID = pid, mid
		return true
	}
	if messageID != "" {
		var meta string
		if db.QueryRowContext(ctx, `SELECT ifnull(metadata, '') FROM chat_messages WHERE id = ?`, messageID).Scan(&meta) == nil {
			if v, err := jsonx.Parse([]byte(meta)); err == nil {
				if o, isObj := jsonx.AsObject(v); isObj && o != nil {
					if model, _ := o.Val("model").(string); model != "" && usable(model) {
						return providerID, modelID, true
					}
				}
			}
		}
	}
	if threadID != "" {
		var model string
		if db.QueryRowContext(ctx, `SELECT ifnull(model, '') FROM chat_threads WHERE id = ?`, threadID).Scan(&model) == nil && usable(model) {
			return providerID, modelID, true
		}
	}
	if v, err := toolmodel.Setting(db, "chat", "defaultModel"); err == nil {
		if model, _ := v.(string); usable(model) {
			return providerID, modelID, true
		}
	}
	if threadID != "" {
		return "", "", false
	}
	rows, err := db.QueryContext(ctx, `SELECT model FROM chat_threads WHERE ifnull(model, '') <> '' AND ifnull(is_incognito, 0) = 0
		GROUP BY model ORDER BY max(updated_at) DESC LIMIT 20`)
	if err != nil {
		return "", "", false
	}
	var recent []string
	for rows.Next() {
		var m string
		if rows.Scan(&m) == nil {
			recent = append(recent, m)
		}
	}
	rows.Close()
	for _, m := range recent {
		if usable(m) {
			return providerID, modelID, true
		}
	}
	return "", "", false
}
