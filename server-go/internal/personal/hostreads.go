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

// FinalReplyText ports policy.ts finalReplyText (getFinalResponseText): the
// text parts after the last tool part, joined by "\n" and trimmed, where an
// AttemptCompletion part counts as its result rather than as a tool call —
// a run that ends through AttemptCompletion reports that result, not the
// opening line before its tools (X: Xezn_w). When nothing follows the last
// tool, all the text plus the completion result (getAssistantResponseText).
func FinalReplyText(parts []any) string {
	var after, texts []string
	completion := ""
	for _, p := range parts {
		o, ok := jsonx.AsObject(p)
		if !ok {
			continue
		}
		t, _ := o.Val("type").(string)
		switch {
		case t == "text":
			if s, ok := o.Val("text").(string); ok {
				after = append(after, s)
				texts = append(texts, s)
			}
		case t == "tool-AttemptCompletion":
			if r := attemptCompletionResult(o); r != "" {
				after = []string{r}
				completion = r
			} else {
				after = nil
			}
		case t == "dynamic-tool" || strings.HasPrefix(t, "tool-"):
			after = nil
		}
	}
	if s := jsonx.TrimJS(strings.Join(after, "\n")); s != "" {
		return s
	}
	text := jsonx.TrimJS(strings.Join(texts, "\n"))
	if completion == "" || strings.Contains(text, completion) {
		return text
	}
	if text != "" {
		return text + "\n\n" + completion
	}
	return completion
}

// attemptCompletionResult is an AttemptCompletion part's result (output,
// else input), trimmed; "" when neither is a non-empty string.
func attemptCompletionResult(p *jsonx.Object) string {
	pick := func(v any) string {
		o, ok := jsonx.AsObject(v)
		if !ok {
			return ""
		}
		s, _ := o.Val("result").(string)
		return jsonx.TrimJS(s)
	}
	if r := pick(p.Val("output")); r != "" {
		return r
	}
	return pick(p.Val("input"))
}
