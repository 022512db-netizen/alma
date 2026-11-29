// Package msgindex holds the pieces of databaseService.indexInsertedMessage
// (electron/database-sqlite.ts) that do not depend on the turn lifecycle:
// the FTS text extraction, the FTS write (updateFtsForMessage) and the
// reference-link write (indexReferenceLinksForMessage). Reindex is a Go
// turn's settle-time reindex (reindexMessageSearchIndex; kill switch
// ALMA_NODE_ROW_REINDEX=1 in internal/turns); inserts stay Node's until the
// lifecycle port owns them.
//
// CJK text is segmented by internal/tokenizer over internal/jieba, a
// pure-Go port of the jieba-wasm cut that tokenizer.ts calls (kill switch
// ALMA_NODE_JIEBA=1 hands CJK text back to Node). The gallery and time-clue indexing stay in
// Node: they decode images or call a model.
package msgindex

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/tokenizer"
)

// Execer is a *sql.DB, *sql.Tx or *sql.Conn.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Text is extractTextFromMessageObject: the text parts of parts (or, when
// parts is not an array, of content), non-empty ones joined by "\n".
func Text(msg any) string {
	m, isObj := jsonx.AsObject(msg)
	if !isObj {
		return ""
	}
	segs, isArr := m.Val("parts").([]any)
	if !isArr {
		segs, isArr = m.Val("content").([]any)
		if !isArr {
			return ""
		}
	}
	var texts []string
	first := true
	for _, p := range segs {
		po, isObj := jsonx.AsObject(p)
		if !isObj || po.Val("type") != "text" {
			continue
		}
		t, isStr := po.Val("text").(string)
		if first && m.Val("role") == "user" && isStr && IsRecoveryText(t) {
			return "" // a startup-recovery injection: nothing in it is the user's to find
		}
		first = false
		if isStr && t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n")
}

// recoveryPrefixes are the envelopes of startup recovery's injected user
// turn (src/lib/recoveryMessage.ts RECOVERY_TEXT_PREFIXES).
var recoveryPrefixes = []string{
	"[System: The app was restarted while you were in the middle of a task",
	"[System: The app was restarted mid-task",
}

// IsRecoveryInjected is isRecoveryInjected over a parsed message and its
// row metadata (nil when unknown).
func IsRecoveryInjected(msg, meta any) bool {
	m, isObj := jsonx.AsObject(msg)
	if !isObj || m.Val("role") != "user" {
		return false
	}
	if md, ok := jsonx.AsObject(meta); ok && (md.Val("isRecoveryInjected") == true || md.Val("source") == "recovery") {
		return true
	}
	segs, isArr := m.Val("parts").([]any)
	if !isArr {
		segs, _ = m.Val("content").([]any)
	}
	for _, p := range segs {
		if po, ok := jsonx.AsObject(p); ok && po.Val("type") == "text" {
			t, _ := po.Val("text").(string)
			return IsRecoveryText(t)
		}
	}
	if t, ok := m.Val("content").(string); ok {
		return IsRecoveryText(t)
	}
	return false
}

// IsRecoveryText is isRecoveryText.
func IsRecoveryText(s string) bool {
	for _, p := range recoveryPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// TextFromJSON is extractTextFromMessageJson: "" for JSON that does not
// parse. ok=false for a lone surrogate escape, which JS keeps and Go's
// decoder turns into U+FFFD.
func TextFromJSON(raw string) (text string, ok bool) {
	if hasSurrogateEscape(raw) {
		return "", false
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return "", true
	}
	return Text(v), true
}

func hasSurrogateEscape(s string) bool {
	s = strings.ToLower(s)
	for _, p := range []string{`\ud8`, `\ud9`, `\uda`, `\udb`, `\udc`, `\udd`, `\ude`, `\udf`} {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// JiebaEnv is the kill switch: set to 1, CJK text goes back to Node.
const JiebaEnv = tokenizer.JiebaEnv

// Tokenize is tokenizeForIndex (internal/tokenizer.ForIndex).
func Tokenize(text string) (string, bool) { return tokenizer.ForIndex(text) }

// ErrNode means the write needs Node (CJK text with the kill switch on,
// or a value Go cannot bind as Node does); nothing has been written.
var ErrNode = errors.New("msgindex: needs Node")

// WriteFTS is updateFtsForMessage's FTS half for the message's text (Text
// or TextFromJSON): the old row is deleted and, for non-empty text, the
// tokenized text inserted. Node logs a failure and goes on to the
// reference links; callers do the same with a non-ErrNode error.
func WriteFTS(ctx context.Context, db Execer, messageID, threadID, text string) error {
	tok, ok := Tokenize(text)
	if !ok {
		return ErrNode
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM messages_fts WHERE message_id = ?`, messageID); err != nil {
		return err
	}
	if text == "" {
		return nil
	}
	_, err := db.ExecContext(ctx, `INSERT INTO messages_fts(message_id, thread_id, content) VALUES (?, ?, ?)`, messageID, threadID, tok)
	return err
}

// Begin is the part of a *sql.DB that ReferenceLinks needs.
type Begin interface {
	Execer
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// ReferenceLinks is indexReferenceLinksForMessage for the message's text
// and role (Node passes 'user' for a string message, else message.role).
// Without an alma:// token the message's edges are deleted; otherwise the
// edges from its slot URI are replaced in one transaction, as
// replaceReferenceLinks does. ErrNode, before any write, for a role that
// is not a string (better-sqlite3 binds undefined and objects its own way).
func ReferenceLinks(ctx context.Context, db Begin, messageID, threadID string, role any, text string, now time.Time) error {
	if text == "" || !strings.Contains(text, "](alma://") {
		_, err := db.ExecContext(ctx, `DELETE FROM reference_links WHERE message_id = ?`, messageID)
		return err
	}
	roleStr, isStr := role.(string)
	if !isStr {
		return ErrNode
	}
	var slot sql.NullString
	err := db.QueryRowContext(ctx, `SELECT slot_id FROM chat_messages WHERE id = ?`, messageID).Scan(&slot)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	slotID := messageID
	if slot.Valid && slot.String != "" {
		slotID = slot.String
	}
	from := refs.FormatURI("thread", threadID, "message", slotID)
	var links []refs.InlineRef
	seen := map[string]bool{}
	for _, t := range refs.ExtractInline(text) {
		if t.URI == from || seen[t.URI] {
			continue
		}
		seen[t.URI] = true
		links = append(links, t)
	}
	stamp := now.UTC().Format("2006-01-02T15:04:05.000Z")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM reference_links WHERE from_uri = ? AND source = ?`, from, "message"); err != nil {
		tx.Rollback() //nolint:errcheck
		return err
	}
	for _, l := range links {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			from, l.URI, l.Kind, l.Label, threadID, messageID, slotID, roleStr, "message", stamp); err != nil {
			tx.Rollback() //nolint:errcheck
			return err
		}
	}
	return tx.Commit()
}

// Reindex is reindexMessageSearchIndex (database-sqlite.ts): the stored row's
// FTS entry and reference links rebuilt from its message JSON, as
// updateFtsForMessage(id, row.threadId, row.message). No row: nothing.
// ErrNode (nothing from this call needs undoing: both writes replace) for a
// message Go cannot read as Node does — JSON that does not parse (drizzle
// throws), a lone surrogate escape, a value that is not an object or a
// string, a CJK text under the jieba kill switch, a role that is not a
// string. Any other error is Node's logged-and-skipped failure: the FTS
// one does not stop the links, and the first is returned for the log.
func Reindex(ctx context.Context, db Begin, messageID string, now time.Time) error {
	var threadID, raw string
	err := db.QueryRowContext(ctx, `SELECT thread_id, message FROM chat_messages WHERE id = ?`, messageID).Scan(&threadID, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if hasSurrogateEscape(raw) {
		return ErrNode
	}
	v, err := jsonx.Parse([]byte(raw))
	if err != nil {
		return ErrNode
	}
	var text string
	var role any
	switch m := v.(type) {
	case string:
		// updateFtsForMessage's string branch: the string is message JSON.
		var ok bool
		if text, ok = TextFromJSON(m); !ok {
			return ErrNode
		}
		role = "user"
	default:
		o, isObj := jsonx.AsObject(v)
		if !isObj {
			return ErrNode
		}
		text, role = Text(v), o.Val("role")
	}
	if text != "" && strings.Contains(text, "](alma://") {
		if _, isStr := role.(string); !isStr {
			return ErrNode
		}
	}
	ftsErr := WriteFTS(ctx, db, messageID, threadID, text)
	if errors.Is(ftsErr, ErrNode) {
		return ErrNode
	}
	if err := ReferenceLinks(ctx, db, messageID, threadID, role, text, now); err != nil {
		if ftsErr == nil {
			ftsErr = err
		}
	}
	return ftsErr
}
