package refs

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

const maxSnippetTextChars = 20000

// snippetText is createSnippetReference's text check: CRLF becomes LF, the
// result is trimmed, and empty or past 20000 UTF-16 units throws (msg).
func snippetText(raw string) (text, msg string) {
	text = jsonx.TrimJS(strings.ReplaceAll(raw, "\r\n", "\n"))
	if text == "" {
		return "", "Snippet text is empty"
	}
	if utf16Len(text) > maxSnippetTextChars {
		return "", "Snippet text too long (max 20000 chars)"
	}
	return text, ""
}

func newSnippetID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "snip-" + hex.EncodeToString(b)
}

// insertSnippet is createReferenceSnippet: the row, then indexBodyReferences
// for the snippet's own URI (its errors swallowed, as Node's are). text and
// title are already normalized; messageID and slot are nil or strings.
func insertSnippet(ctx context.Context, db *sql.DB, threadID string, messageID, slot any, text string, title any) (string, string, *jsonx.Object, error) {
	id := newSnippetID()
	uri, err := insertSnippetRow(ctx, db, id, threadID, messageID, slot, text, sha1Hex(text), title)
	if err != nil {
		return "", "", nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT * FROM reference_snippets WHERE id = ?`, id)
	if err != nil {
		return uri, id, nil, err
	}
	list, err := rowsJSON(rows)
	if err != nil || len(list) == 0 {
		return uri, id, nil, errDefer
	}
	return uri, id, list[0].(*jsonx.Object), nil
}

func sha1Hex(text string) string {
	sum := sha1.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

// insertSnippetRow is createReferenceSnippet's insert and its
// indexBodyReferences; the snippet's URI.
func insertSnippetRow(ctx context.Context, db *sql.DB, id, threadID string, messageID, slot any, text, hash string, title any) (string, error) {
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if _, err := db.ExecContext(ctx, `INSERT INTO reference_snippets (id, thread_id, message_id, slot_id, text, text_hash, title, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, threadID, messageID, slot, text, hash, title, now); err != nil {
		return "", err
	}
	uri := FormatURI("snippet", id)
	indexSnippetBody(ctx, db, uri, text, threadID)
	return uri, nil
}

// IndexBody (G23) is indexBodyReferences(uri, text) with no threadId, for
// a skill's body.
func IndexBody(ctx context.Context, db *sql.DB, uri, text string) {
	indexSnippetBody(ctx, db, uri, text, nil)
}

// indexSnippetBody is indexBodyReferences(uri, text, {threadId}): without a
// reference the body-sourced edges go; otherwise they are replaced by the
// distinct references in order, each with its first label. threadID is a
// string or nil (NULL).
func indexSnippetBody(ctx context.Context, db *sql.DB, uri, text string, threadID any) {
	if !strings.Contains(text, "](alma://") {
		_, _ = db.ExecContext(ctx, `DELETE FROM reference_links WHERE from_uri = ? AND source = 'body'`, uri)
		return
	}
	seen := map[string]bool{}
	var refs []inlineRef
	for _, t := range extractInline(text) {
		if t.uri == uri || seen[t.uri] {
			continue
		}
		seen[t.uri] = true
		refs = append(refs, t)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM reference_links WHERE from_uri = ? AND source = ?`, uri, "body"); err != nil {
		return
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	for _, t := range refs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, ?, ?, ?, NULL, NULL, ?, ?, ?)`,
			uri, t.uri, t.kind, t.label, threadID, "body", "body", now); err != nil {
			return
		}
	}
	_ = tx.Commit()
}

// POST /api/refs/snippets: createSnippetReference plus its broadcast. What
// Node would bind or call a method on with a non-string (threadId, text,
// messageId, title) stays in Node.
func (s *Service) createSnippet(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	if !jsonx.Truthy(b.Val("threadId")) || !jsonx.Truthy(b.Val("text")) {
		httpx.Error(w, r, 400, "threadId and text are required")
		return nil
	}
	if hasSurrogateEscape(body) {
		return errDefer
	}
	threadID, isStr := b.Val("threadId").(string)
	if !isStr {
		return errDefer
	}
	raw, isStr := b.Val("text").(string)
	if !isStr {
		return errDefer
	}
	var messageID any
	switch m := b.Val("messageId").(type) {
	case nil:
	case string:
		messageID = m
	default:
		return errDefer
	}
	rawTitle := b.Val("title")
	if _, isStr := rawTitle.(string); rawTitle != nil && !isStr {
		return errDefer
	}
	text, msg := snippetText(raw)
	if msg != "" {
		httpx.Error(w, r, 400, msg)
		return nil
	}
	db := s.db("reference_snippets", "reference_links", "chat_messages")
	if db == nil {
		return errDefer
	}
	ctx := r.Context()
	var slot any
	if m, _ := messageID.(string); m != "" {
		// getMessageById: drizzle parses the row's message, so one that is
		// not JSON makes Node throw.
		var slotCol sql.NullString
		var message string
		switch err := db.QueryRowContext(ctx, `SELECT slot_id, message FROM chat_messages WHERE id = ?`, m).Scan(&slotCol, &message); err {
		case sql.ErrNoRows:
		case nil:
			if hasSurrogateEscape([]byte(message)) {
				return errDefer
			}
			if _, err := jsonx.Parse([]byte(message)); err != nil {
				return errDefer
			}
			slot = m
			if slotCol.Valid && slotCol.String != "" {
				slot = slotCol.String
			}
		default:
			return errDefer
		}
	}
	title, msg := normalizeSnippetTitle(rawTitle)
	if msg != "" {
		httpx.Error(w, r, 400, msg)
		return nil
	}
	uri, id, row, err := insertSnippet(ctx, db, threadID, messageID, slot, text, title)
	if uri == "" {
		return errDefer // nothing written
	}
	if err != nil {
		// The row is written; Node would have answered it from its own read.
		httpx.Error(w, r, 400, err.Error())
		return nil
	}
	s.effect(nil, "reference_snippet_created", obj("uri", uri, "id", id, "threadId", threadID))
	httpx.JSON(w, r, 200, obj("uri", uri, "id", id, "row", row))
	return nil
}
