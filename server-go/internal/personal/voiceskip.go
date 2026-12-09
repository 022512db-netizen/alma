package personal

// G177: voiceReply (server.ts maybeVoiceReply) reads a reply out only when
// Settings → tts.auto wants it. Most replies want none, and Node was woken
// for each of them just to find that out. voiceReplySkip answers here when
// Go is sure Node would do nothing; reading one out (TTS) stays Node's.

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// voiceReplySkip is true where maybeVoiceReply surely returns without a
// voice: no such assistant reply in the thread, a hidden repeat, no text,
// tts.auto "off", or (inbound or unset) a thread where no message carries a
// voice, so the reply cannot answer one. Anything else asks Node.
func (h *NodeHost) voiceReplySkip(ctx context.Context, threadID, messageID string) bool {
	db := h.readDB()
	if db == nil {
		return false
	}
	var thread, msg, meta sql.NullString
	err := db.QueryRowContext(ctx, `SELECT thread_id, message, metadata FROM chat_messages WHERE id = ?`, messageID).Scan(&thread, &msg, &meta)
	if errors.Is(err, sql.ErrNoRows) {
		return true
	}
	if err != nil || !msg.Valid {
		return false
	}
	if thread.String != threadID {
		return true
	}
	mv, err := jsonx.Parse([]byte(msg.String))
	if err != nil {
		return false
	}
	m, ok := jsonx.AsObject(mv)
	if !ok {
		return false
	}
	if m.Val("role") != "assistant" {
		return true
	}
	if meta.Valid {
		v, err := jsonx.Parse([]byte(meta.String))
		if err != nil {
			return false
		}
		if o, ok := jsonx.AsObject(v); ok && jsonx.Truthy(o.Val("personalDuplicateOf")) {
			return true
		}
	}
	// (parts ?? []).map(p => p.type === 'text' && typeof p.text === 'string' ? p.text : '')
	var texts []string
	if parts := m.Val("parts"); parts != nil {
		list, ok := parts.([]any)
		if !ok {
			return false // .map of a non-array throws
		}
		for _, p := range list {
			o, ok := jsonx.AsObject(p)
			if !ok {
				return false // a primitive part: Go is not sure of p.type
			}
			if t, ok := o.Val("text").(string); ok && o.Val("type") == "text" && t != "" {
				texts = append(texts, t)
			}
		}
	}
	if jsonx.TrimJS(strings.Join(texts, "\n\n")) == "" {
		return true
	}
	auto, ok := h.ttsAuto(ctx)
	if !ok {
		return false
	}
	switch auto {
	case "off":
		return true
	case "always", "smart":
		return false
	}
	var one int
	err = db.QueryRowContext(ctx, `SELECT 1 FROM chat_messages WHERE thread_id = ? AND instr(metadata, '"voice"') > 0 LIMIT 1`, threadID).Scan(&one)
	return errors.Is(err, sql.ErrNoRows)
}

// ttsAuto is parseStoredSettings(getSettings()).tts?.auto as a string, ""
// for none; a row parseStoredSettings throws on is "off" (nothing is read
// out then). ok false: the row could not be read.
func (h *NodeHost) ttsAuto(ctx context.Context) (string, bool) {
	var raw string
	err := h.readDB().QueryRowContext(ctx, `SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", true
	}
	if err != nil {
		return "", false
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return "off", true
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return "off", true
	}
	tts, _ := jsonx.AsObject(o.Val("tts"))
	if tts == nil {
		return "", true
	}
	if s, ok := tts.Val("auto").(string); ok {
		return s, true
	}
	if tts.Val("auto") == nil {
		return "", true
	}
	return "", false // a non-string auto: Go is not sure
}
