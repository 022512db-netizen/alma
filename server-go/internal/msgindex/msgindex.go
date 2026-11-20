// Package msgindex holds the pieces of databaseService.indexInsertedMessage
// (electron/database-sqlite.ts) that do not depend on the turn lifecycle:
// the FTS text extraction, the FTS write (updateFtsForMessage) and the
// reference-link write (indexReferenceLinksForMessage). Nothing calls them
// yet; the lifecycle port wires them in once Go owns message inserts.
//
// CJK text is segmented by internal/jieba, a pure-Go port of the
// jieba-wasm cut that tokenizer.ts calls (kill switch ALMA_NODE_JIEBA=1
// hands CJK text back to Node). The gallery and time-clue indexing stay in
// Node: they decode images or call a model.
package msgindex

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jieba"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/refs"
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
	for _, p := range segs {
		po, isObj := jsonx.AsObject(p)
		if !isObj || po.Val("type") != "text" {
			continue
		}
		if t, isStr := po.Val("text").(string); isStr && t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n")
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

// cjk is tokenizer.ts CJK_REGEX (one character) and CJK_SEQUENCE_REGEX
// (a run).
var (
	cjk    = regexp.MustCompile(`[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{3040}-\x{309f}\x{30a0}-\x{30ff}\x{ac00}-\x{d7af}]`)
	cjkRun = regexp.MustCompile(`[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{3040}-\x{309f}\x{30a0}-\x{30ff}\x{ac00}-\x{d7af}]+`)
)

// JiebaEnv is the kill switch: set to 1, CJK text goes back to Node.
const JiebaEnv = "ALMA_NODE_JIEBA"

// Tokenize is tokenizeForIndex: text without CJK is indexed as it is; in
// text with CJK each CJK run is replaced by its jieba words joined by
// spaces, and the pieces (runs and the text between them) are joined by
// spaces. ok=false, for Node, when the kill switch is on or CJK text is
// not valid UTF-8 (the CJK ranges are all in the BMP, so on valid text
// UTF-8 runes and JS's UTF-16 units find the same runs).
func Tokenize(text string) (string, bool) {
	if text == "" || !cjk.MatchString(text) {
		return text, true
	}
	if os.Getenv(JiebaEnv) == "1" || !utf8.ValidString(text) {
		return "", false
	}
	var parts []string
	last := 0
	for _, m := range cjkRun.FindAllStringIndex(text, -1) {
		if m[0] > last {
			parts = append(parts, text[last:m[0]])
		}
		parts = append(parts, strings.Join(jieba.Cut(text[m[0]:m[1]]), " "))
		last = m[1]
	}
	if last < len(text) {
		parts = append(parts, text[last:])
	}
	return strings.Join(parts, " "), true
}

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
