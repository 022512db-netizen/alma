package personal

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G11: the personal-host ops whose Node lambdas are plain database reads
// (threadModel, defaultModel, messageText) are answered here.
// ALMA_NODE_GEN_PERSONAL_HOST=1 (or OWNER / REGISTRY) sends them to Node.

// HostReadsInGo reports whether the G11 reads are Go's.
func HostReadsInGo() bool {
	return os.Getenv("ALMA_NODE_GEN_PERSONAL_HOST") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

func (h *NodeHost) readDB() *sql.DB {
	if h.DB == nil || !HostReadsInGo() {
		return nil
	}
	return h.DB()
}

// threadModelGo is `getThreadById(id)?.model || null`; ok false asks Node.
func (h *NodeHost) threadModelGo(ctx context.Context, id string) (string, bool) {
	db := h.readDB()
	if db == nil {
		return "", false
	}
	var model sql.NullString
	err := db.QueryRowContext(ctx, `SELECT model FROM chat_threads WHERE id = ?`, id).Scan(&model)
	if errors.Is(err, sql.ErrNoRows) {
		return "", true
	}
	if err != nil {
		return "", false
	}
	return model.String, true
}

// defaultModelGo is `parseStoredSettings(getSettings())?.chat?.defaultModel
// || null` inside Node's try/catch: anything unreadable is null. A truthy
// non-string comes back as "" (NodeHost.str), as from Node.
func (h *NodeHost) defaultModelGo(ctx context.Context) (string, bool) {
	db := h.readDB()
	if db == nil {
		return "", false
	}
	var raw string
	err := db.QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", true
	}
	if err != nil {
		return "", false
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return "", true
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", true
	}
	chat, _ := jsonx.AsObject(o.Val("chat"))
	if chat == nil {
		return "", true
	}
	s, _ := chat.Val("defaultModel").(string)
	return s, true
}

// messageTextGo is `finalReplyText(getMessageById(id)?.message?.parts)`,
// null when parts is not an array; ok false asks Node (a read error, a
// message column that is not JSON: drizzle throws there).
func (h *NodeHost) messageTextGo(ctx context.Context, id string) (string, bool) {
	db := h.readDB()
	if db == nil {
		return "", false
	}
	var msg sql.NullString
	err := db.QueryRowContext(ctx, `SELECT message FROM chat_messages WHERE id = ?`, id).Scan(&msg)
	if errors.Is(err, sql.ErrNoRows) {
		return "", true
	}
	if err != nil {
		return "", false
	}
	if !msg.Valid {
		return "", true
	}
	v, err := jsonx.Parse([]byte(msg.String))
	if err != nil {
		return "", false
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		return "", true
	}
	parts, ok := o.Val("parts").([]any)
	if !ok {
		return "", true
	}
	return FinalReplyText(parts), true
}

// FinalReplyText ports policy.ts finalReplyText: the text parts after the
// last tool part, joined by "\n" and trimmed; all text parts when that is
// empty.
func FinalReplyText(parts []any) string {
	typeOf := func(p any) any {
		if o, ok := jsonx.AsObject(p); ok {
			return o.Val("type")
		}
		return nil
	}
	textOf := func(xs []any) string {
		var out []string
		for _, p := range xs {
			if typeOf(p) != "text" {
				continue
			}
			o, _ := jsonx.AsObject(p)
			if s, ok := o.Val("text").(string); ok {
				out = append(out, s)
			}
		}
		return jsonx.TrimJS(strings.Join(out, "\n"))
	}
	start := 0
	for i, p := range parts {
		if t, ok := typeOf(p).(string); ok && (strings.HasPrefix(t, "tool-") || t == "dynamic-tool") {
			start = i + 1
		}
	}
	if s := textOf(parts[start:]); s != "" {
		return s
	}
	return textOf(parts)
}
