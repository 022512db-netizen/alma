package refs

// G23: the link routes that stay out of the resolver — the manual link
// write (links.ts createManualLink), the backlinks list with its excerpts
// (getBacklinks) and the context block (GET /api/refs/context, built by
// turnrefs through the Context hook).

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

func (s *Service) linksIdle() bool { return s.LinksIdle != nil && s.LinksIdle() }

// POST /api/refs/link
func (s *Service) link(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok || hasSurrogateEscape(body) {
		return errDefer
	}
	fromRaw, toRaw := b.Val("fromUri"), b.Val("toUri")
	if !jsonx.Truthy(fromRaw) || !jsonx.Truthy(toRaw) {
		httpx.Error(w, r, 400, "fromUri and toUri are required")
		return nil
	}
	fs, okF := fromRaw.(string)
	ts, okT := toRaw.(string)
	if !okF || !okT {
		return errDefer // parseReferenceUri of a non-string
	}
	var label any
	switch l := b.Val("label").(type) {
	case nil:
	case string:
		label = l
	default:
		return errDefer // better-sqlite3 binds or refuses it
	}
	from, _, okF := ParseURI(fs)
	to, toKind, okT := ParseURI(ts)
	if !okF || !okT {
		httpx.Error(w, r, 400, "Both endpoints must be reference URIs")
		return nil
	}
	if !s.linksIdle() {
		return errDefer
	}
	if from != to {
		db := s.db("reference_links")
		if db == nil {
			return errDefer
		}
		if _, err := db.ExecContext(r.Context(), `INSERT OR REPLACE INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES (?, ?, ?, ?, NULL, NULL, NULL, 'manual', 'manual', ?)`,
			from, to, toKind, label, isoTime(s.now())); err != nil {
			return errDefer
		}
	}
	all := "" // invalidateResolveCache(): every entry
	s.effect(&all, "reference_link_changed", obj("fromUri", fromRaw, "toUri", toRaw, "op", "link"))
	httpx.JSON(w, r, 200, obj("ok", true))
	return nil
}

// GET /api/refs/backlinks
func (s *Service) backlinks(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return errDefer
	}
	uri, _ := qstr(v, "uri")
	if uri == "" {
		httpx.Error(w, r, 400, "uri is required")
		return nil
	}
	limit, ok := limitParam(v, "limit", 50)
	if !ok || !s.linksIdle() {
		return errDefer
	}
	db := s.db("reference_links", "chat_messages", "chat_threads")
	if db == nil {
		return errDefer
	}
	out, err := readBacklinks(r.Context(), db, canonical(uri), limit)
	if err != nil {
		return errDefer
	}
	httpx.JSON(w, r, 200, obj("uri", uri, "backlinks", out))
	return nil
}

// readBacklinks is getBacklinks(canonical, limit) in one read transaction.
func readBacklinks(ctx context.Context, db *sql.DB, toURI string, limit int64) ([]any, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	rows, err := tx.QueryContext(ctx, `SELECT * FROM reference_links WHERE to_uri = ? ORDER BY created_at DESC LIMIT ?`, toURI, limit)
	if err != nil {
		return nil, err
	}
	list, err := rowsJSON(rows)
	if err != nil {
		return nil, err
	}
	titles := map[string]any{}
	out := []any{}
	for _, v := range list {
		row := v.(*jsonx.Object)
		thread, _ := row.Val("thread_id").(string)
		if t := row.Val("thread_id"); t != nil {
			if _, isStr := t.(string); !isStr {
				return nil, errDefer
			}
			if _, seen := titles[thread]; !seen && thread != "" {
				t, err := threadshttp.ThreadRow(tx, thread)
				if err != nil {
					return nil, err
				}
				if t != nil {
					titles[thread] = t.Val("title")
				}
			}
		}
		b, err := backlinkOf(tx, row, toURI, titles)
		if err != nil {
			return nil, err
		}
		if b != nil {
			out = append(out, b)
		}
	}
	return out, nil
}

// backlinkOf is rowToBacklink: nil for a row with no thread or slot.
func backlinkOf(tx *sql.Tx, row *jsonx.Object, toURI string, titles map[string]any) (*jsonx.Object, error) {
	thread, _ := row.Val("thread_id").(string)
	slot, isStr := row.Val("slot_id").(string)
	if row.Val("slot_id") != nil && !isStr {
		return nil, errDefer
	}
	if thread == "" || slot == "" {
		return nil, nil
	}
	m, err := threadshttp.MessageBySlot(tx, thread, slot)
	if err != nil {
		return nil, err
	}
	b := jsonx.NewObject()
	b.Set("fromUri", row.Val("from_uri"))
	b.Set("threadId", thread)
	if t, ok := titles[thread]; ok {
		b.Set("threadTitle", t)
	}
	var msg *jsonx.Object
	if m != nil {
		if msg, _ = jsonx.AsObject(m.Val("message")); msg == nil {
			return nil, errDefer // Node's message.message.role throws
		}
	}
	messageID := row.Val("message_id")
	if m != nil {
		messageID = m.Val("id")
	} else if messageID == nil {
		messageID = ""
	}
	b.Set("messageId", messageID)
	b.Set("slotId", slot)
	role := row.Val("role")
	if role == nil {
		if msg != nil {
			role = msg.Val("role")
		}
		if role == nil {
			role = "user"
		}
	}
	b.Set("role", role)
	if m != nil {
		text, ok := uiMessageText(m.Val("message"))
		if !ok {
			return nil, errDefer
		}
		ex, ok := excerptAround(text, toURI, 90)
		if !ok {
			return nil, errDefer
		}
		b.Set("excerpt", ex)
		b.Set("createdAt", m.Val("createdAt"))
	} else {
		b.Set("excerpt", "(message no longer exists)")
		b.Set("createdAt", row.Val("created_at"))
	}
	return b, nil
}

// excerptAround is links.ts excerptAround: the text around the first token
// naming toURI, references rendered as @label. ok=false for a cut through
// a surrogate pair.
func excerptAround(text, toURI string, radius int) (string, bool) {
	plain := StripInline(text)
	hitAt, label := -1, ""
	for i := 0; i < len(text); {
		at := strings.IndexByte(text[i:], '@')
		if at < 0 {
			break
		}
		at += i
		if ref, n, ok := matchInline(text, at); ok {
			if ref.uri == toURI {
				hitAt, label = at, ref.label
				break
			}
			i = at + n
		} else {
			i = at + 1
		}
	}
	if hitAt < 0 {
		return clip(plain, radius*2)
	}
	before := len16(StripInline(text[:hitAt]))
	pu := utf16.Encode([]rune(plain))
	start := max(0, before-radius)
	end := min(len(pu), before+len16(label)+1+radius)
	start = min(start, end) // String.prototype.slice: empty when start > end
	if start > 0 && start < len(pu) && pu[start] >= 0xDC00 && pu[start] <= 0xDFFF {
		return "", false
	}
	if end > 0 && end < len(pu) && pu[end-1] >= 0xD800 && pu[end-1] <= 0xDBFF {
		return "", false
	}
	mid := jsonx.TrimJS(collapseSpace(string(utf16.Decode(pu[start:end]))))
	if start > 0 {
		mid = "…" + mid
	}
	if end < len(pu) {
		mid += "…"
	}
	return mid, true
}

// GET /api/refs/context
func (s *Service) refContext(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return errDefer
	}
	threadID, _ := qstr(v, "threadId")
	if threadID == "" {
		httpx.Error(w, r, 400, "threadId is required")
		return nil
	}
	if s.Context == nil || !s.linksIdle() {
		return errDefer
	}
	text, found, err := s.Context(r.Context(), threadID)
	if err != nil {
		return errDefer
	}
	if !found {
		httpx.Error(w, r, 404, "thread not found")
		return nil
	}
	httpx.JSON(w, r, 200, obj("threadId", threadID, "context", text))
	return nil
}
