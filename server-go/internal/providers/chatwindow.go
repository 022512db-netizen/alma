package providers

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ChatWindowsKey is the thread metadata key with the context windows set for
// one chat, per model it runs on: {"<providerId>:<modelId>": tokens}. 0 is
// automatic for this chat, whatever the model itself is set to
// (Discord: tangcuyu). electron/chat-context-window.ts is the Node twin.
const ChatWindowsKey = "contextWindows"

const chatWindowMax = 100_000_000

// ChatWindow is the window metadata sets for the model; ok is false when it
// sets none.
func ChatWindow(metadata *jsonx.Object, providerID, modelID string) (window int, ok bool) {
	if metadata == nil {
		return 0, false
	}
	all, isObj := jsonx.AsObject(metadata.Val(ChatWindowsKey))
	if !isObj || all == nil {
		return 0, false
	}
	n, isNum := all.Val(providerID + ":" + modelID).(float64)
	if !isNum || n < 0 || n > chatWindowMax || n != float64(int(n)) {
		return 0, false
	}
	return int(n), true
}

// WithChatWindow is a provider row as a chat with its own window for the
// model sees it: the model's Context Window override replaced by the chat's,
// or removed when that is 0. The row given is not changed.
func WithChatWindow(row *jsonx.Object, modelID string, window int) *jsonx.Object {
	if row == nil {
		return nil
	}
	edit := func(m *jsonx.Object) *jsonx.Object {
		out := m.Clone()
		caps := jsonx.NewObject()
		if o, ok := jsonx.AsObject(m.Val("capabilityOverrides")); ok && o != nil {
			caps = o.Clone()
		}
		if window > 0 {
			caps.Set("contextWindow", float64(window))
		} else {
			caps.Delete("contextWindow")
		}
		out.Set("capabilityOverrides", caps)
		return out
	}
	list, _ := row.Val("availableModels").([]any)
	models := make([]any, 0, len(list)+1)
	found := false
	for _, m := range list {
		if mo, ok := jsonx.AsObject(m); ok && mo != nil && !found && mo.Val("id") == modelID {
			m, found = edit(mo), true
		}
		models = append(models, m)
	}
	if !found {
		m := jsonx.NewObject()
		m.Set("id", modelID)
		models = append(models, edit(m))
	}
	out := row.Clone()
	out.Set("availableModels", models)
	return out
}

// ChatWindowOf reads threadID's own window for the model.
func ChatWindowOf(ctx context.Context, db *sql.DB, threadID, providerID, modelID string) (window int, ok bool) {
	if db == nil || threadID == "" {
		return 0, false
	}
	var raw sql.NullString
	err := db.QueryRowContext(ctx, `SELECT CASE WHEN json_valid("metadata") THEN json_object('`+ChatWindowsKey+`', json_extract("metadata", '$.`+ChatWindowsKey+`')) END FROM "chat_threads" WHERE "id" = ?`, threadID).Scan(&raw)
	if err != nil || !raw.Valid {
		return 0, false
	}
	v, err := jsonx.Parse([]byte(raw.String))
	if err != nil {
		return 0, false
	}
	meta, _ := jsonx.AsObject(v)
	return ChatWindow(meta, providerID, modelID)
}

// ForChat is row as threadID's chat sees it: unchanged unless the chat has
// its own window for the model.
func ForChat(ctx context.Context, db *sql.DB, threadID string, row *jsonx.Object, providerID, modelID string) *jsonx.Object {
	if row == nil {
		return nil
	}
	if n, ok := ChatWindowOf(ctx, db, threadID, providerID, modelID); ok {
		return WithChatWindow(row, modelID, n)
	}
	return row
}
