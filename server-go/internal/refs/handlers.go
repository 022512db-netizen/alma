package refs

import (
	"context"
	"math"
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

type resolveThreadKey struct{}

// ResolveThreadID returns the threadId carried on ctx by /api/refs/resolve.
func ResolveThreadID(ctx context.Context) string {
	s, _ := ctx.Value(resolveThreadKey{}).(string)
	return s
}

// WithResolveThreadID attaches threadID to ctx for /api/refs/resolve callers.
func WithResolveThreadID(ctx context.Context, threadID string) context.Context {
	if threadID == "" {
		return ctx
	}
	return context.WithValue(ctx, resolveThreadKey{}, threadID)
}

const maxSnippetTitleChars = 80

// POST /api/refs/time-clues/ignore
func (s *Service) ignoreTimeClue(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	id, isStr := b.Val("id").(string)
	if !isStr || id == "" || utf16Len(id) > 64 {
		httpx.Error(w, r, 400, "Clue ID required")
		return nil
	}
	db := s.db("message_time_clues", "team_time_clues")
	if db == nil {
		return errDefer
	}
	res, err := db.ExecContext(r.Context(), `UPDATE message_time_clues SET ignored=1 WHERE id=?`, id)
	if err != nil {
		return errDefer
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		res, err = db.ExecContext(r.Context(), `UPDATE team_time_clues SET ignored=1 WHERE id=?`, id)
		if err != nil {
			return errDefer
		}
		n, _ = res.RowsAffected()
	}
	if n == 0 {
		httpx.Error(w, r, 404, "Clue not found")
		return nil
	}
	s.effect(nil, "time_clues_changed", obj("id", id))
	httpx.JSON(w, r, 200, obj("ok", true))
	return nil
}

func safeInteger(v any) bool {
	f, ok := v.(float64)
	return ok && f == math.Trunc(f) && math.Abs(f) <= 1<<53-1
}

// POST /api/refs/time-index (G395: indexed in Go with the tool model, s.Small)
func (s *Service) timeIndex(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	threadID, isStr := b.Val("threadId").(string)
	bad := !isStr
	offsets := [2]int{}
	for i, k := range []string{"offset", "chunkOffset"} {
		if v, has := b.Get(k); has && (!safeInteger(v) || v.(float64) < 0) {
			bad = true
		} else if has {
			offsets[i] = int(v.(float64))
		}
	}
	if bad {
		httpx.Error(w, r, 400, "threadId and non-negative integer offsets required")
		return nil
	}
	return s.timeIndexInGo(w, r, threadID, offsets[0], offsets[1]) // G395
}

// GET|POST /api/refs/resolve (validation; resolving runs Node's providers)
func (s *Service) resolve(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	v, ok := query(r)
	if !ok {
		return errDefer
	}
	var b *jsonx.Object
	if r.Method == http.MethodGet {
		if len(body) > 0 {
			return errDefer
		}
		b = jsonx.NewObject()
	} else if b, ok = httpx.JSONBody(r, body, over); !ok {
		return errDefer
	}
	fq, _ := qstr(v, "full")
	full := fq == "1" || fq == "true" || b.Val("full") == true
	tid, _ := qstr(v, "threadId")
	if tid == "" {
		if s, ok := b.Val("threadId").(string); ok {
			tid = s
		}
	}
	rctx := WithResolveThreadID(r.Context(), tid)
	if many, ok := b.Val("uris").([]any); ok {
		return s.resolveMany(w, r.WithContext(rctx), many, full)
	}
	var single any
	if q, has := qstr(v, "uri"); has {
		single = q
	} else {
		single = b.Val("uri")
	}
	if !jsonx.Truthy(single) {
		httpx.Error(w, r, 400, "uri is required")
		return nil
	}
	u, isStr := single.(string)
	if !isStr {
		return errDefer
	}
	_, kind, ok := ParseURI(u)
	if !ok {
		httpx.Error(w, r, 400, "Not a reference URI: "+u)
		return nil
	}
	if s.Resolve == nil || !s.linksIdle() {
		return httpx.DeferBecause("links not idle")
	}
	res, _, err := s.Resolve(rctx, u, full)
	if err != nil {
		return httpx.DeferBecause("kind " + kind) // G447: a fixed word of Kinds
	}
	httpx.JSON(w, r, 200, res)
	return nil
}

// resolveMany is resolveReferences(uris.slice(0, 64)): each distinct entry,
// unparseable ones dropped.
func (s *Service) resolveMany(w http.ResponseWriter, r *http.Request, many []any, full bool) error {
	if s.Resolve == nil || !s.linksIdle() {
		return httpx.DeferBecause("links not idle")
	}
	if len(many) > 64 {
		many = many[:64]
	}
	seen := map[string]bool{}
	results := []any{}
	for _, e := range many {
		u, ok := e.(string)
		if !ok {
			return errDefer // parseReferenceUri of a non-string
		}
		if seen[u] {
			continue
		}
		seen[u] = true
		res, found, err := s.Resolve(r.Context(), u, full)
		if err != nil {
			_, kind, _ := ParseURI(u)
			return httpx.DeferBecause("kind " + kind)
		}
		if found {
			results = append(results, res)
		}
	}
	httpx.JSON(w, r, 200, obj("results", results))
	return nil
}

// GET /api/refs/outlinks
func (s *Service) outlinks(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return errDefer
	}
	uri, _ := qstr(v, "uri")
	if uri == "" {
		httpx.Error(w, r, 400, "uri is required")
		return nil
	}
	db := s.db("reference_links")
	if db == nil {
		return errDefer
	}
	rows, err := db.QueryContext(r.Context(), `SELECT to_uri, to_kind, label FROM reference_links WHERE from_uri = ? ORDER BY id ASC`, canonical(uri))
	if err != nil {
		return errDefer
	}
	list, err := rowsJSON(rows)
	if err != nil {
		return errDefer
	}
	out := make([]any, len(list))
	for i, row := range list {
		o := row.(*jsonx.Object)
		out[i] = obj("uri", o.Val("to_uri"), "kind", o.Val("to_kind"), "label", o.Val("label"))
	}
	httpx.JSON(w, r, 200, obj("uri", uri, "outlinks", out))
	return nil
}

// POST /api/refs/backlink-counts
func (s *Service) backlinkCounts(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok || hasSurrogateEscape(body) {
		return errDefer
	}
	raw, _ := b.Val("uris").([]any)
	if len(raw) > 200 {
		raw = raw[:200]
	}
	uris := make([]any, len(raw))
	for i, u := range raw {
		str, isStr := u.(string)
		if !isStr {
			return errDefer // better-sqlite3 binds or rejects other types its own way
		}
		uris[i] = canonical(str)
	}
	counts := jsonx.NewObject()
	if len(uris) > 0 {
		db := s.db("reference_links")
		if db == nil {
			return errDefer
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(uris)), ",")
		rows, err := db.QueryContext(r.Context(), `SELECT to_uri AS uri, COUNT(*) AS n FROM reference_links WHERE to_uri IN (`+ph+`) GROUP BY to_uri`, uris...)
		if err != nil {
			return errDefer
		}
		list, err := rowsJSON(rows)
		if err != nil {
			return errDefer
		}
		for _, row := range list {
			o := row.(*jsonx.Object)
			counts.Set(jsonx.ToString(o.Val("uri")), o.Val("n"))
		}
	}
	httpx.JSON(w, r, 200, obj("counts", counts))
	return nil
}

// GET /api/refs/recent
func (s *Service) recent(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return errDefer
	}
	limit, ok := limitParam(v, "limit", 20)
	if !ok {
		return errDefer
	}
	kind, _ := qstr(v, "kind")
	db := s.db("reference_links")
	if db == nil {
		return errDefer
	}
	where, args := "", []any{limit}
	if kind != "" {
		where, args = "WHERE to_kind = ?", []any{kind, limit}
	}
	rows, err := db.QueryContext(r.Context(), `SELECT to_uri AS uri, to_kind AS kind, MAX(label) AS label, COUNT(*) AS count, MAX(created_at) AS lastAt FROM reference_links `+where+` GROUP BY to_uri ORDER BY lastAt DESC LIMIT ?`, args...)
	if err != nil {
		return errDefer
	}
	list, err := rowsJSON(rows)
	if err != nil {
		return errDefer
	}
	httpx.JSON(w, r, 200, obj("items", list))
	return nil
}

// GET /api/refs/snippets
func (s *Service) listSnippets(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	v, ok := query(r)
	if !ok {
		return errDefer
	}
	limit, ok := limitParam(v, "limit", 50)
	if !ok {
		return errDefer
	}
	db := s.db("reference_snippets")
	if db == nil {
		return errDefer
	}
	t, _ := qstr(v, "threadId")
	q, _ := qstr(v, "q")
	where, args := snippetWhere(t, q)
	args = append(args, limit)
	rows, err := db.QueryContext(r.Context(), `SELECT * FROM reference_snippets `+where+` ORDER BY created_at DESC LIMIT ?`, args...)
	if err != nil {
		return errDefer
	}
	list, err := rowsJSON(rows)
	if err != nil {
		return errDefer
	}
	httpx.JSON(w, r, 200, obj("snippets", list))
	return nil
}

// POST /api/refs/translate (G394: translated in Go with the tool model, s.Small)
func (s *Service) translate(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	arr, _ := b.Val("segments").([]any)
	n, total := 0, 0
	var segments []string
	for _, seg := range arr {
		if str, isStr := seg.(string); isStr {
			n++
			total += utf16Len(str)
			segments = append(segments, str)
		}
	}
	if n == 0 {
		httpx.Error(w, r, 400, "segments are required")
		return nil
	}
	if hasSurrogateEscape(body) {
		return errDefer // lengths count UTF-16 units of what Go cannot hold
	}
	if n > 80 || total > 12000 {
		httpx.Error(w, r, 413, "Selection too long to translate in place — select less text.")
		return nil
	}
	return s.translateInGo(w, r, b, segments) // G394
}

// POST /api/refs/snippets/from-turns (G396: the excerpt is built in Go, g396_fromturns.go)
func (s *Service) fromTurns(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	ids, isArr := b.Val("anchorMessageIds").([]any)
	if !jsonx.Truthy(b.Val("threadId")) || !isArr || len(ids) == 0 {
		httpx.Error(w, r, 400, "threadId and anchorMessageIds are required")
		return nil
	}
	return s.fromTurnsInGo(w, r, b, body, ids) // G396
}

// normalizeSnippetTitle is providers.ts's: whitespace runs collapse, the
// result is trimmed, empty is null, and more than 80 UTF-16 units throws.
func normalizeSnippetTitle(v any) (any, string) {
	t, isStr := v.(string)
	if !isStr {
		return nil, ""
	}
	var b strings.Builder
	space := false
	for _, r := range t {
		if jsonx.IsJSSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	title := jsonx.TrimJS(b.String())
	if title == "" {
		return nil, ""
	}
	if utf16Len(title) > maxSnippetTitleChars {
		return nil, "Snippet name too long (max 80 chars)"
	}
	return title, ""
}

// PATCH /api/refs/snippets/:id
func (s *Service) renameSnippet(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return errDefer
	}
	if !b.Has("title") {
		httpx.Error(w, r, 400, "title is required")
		return nil
	}
	if hasSurrogateEscape(body) {
		return errDefer
	}
	id := router.Param(r, "id")
	title, msg := normalizeSnippetTitle(b.Val("title"))
	if msg != "" {
		httpx.Error(w, r, 400, msg)
		return nil
	}
	db := s.db("reference_snippets")
	if db == nil {
		return errDefer
	}
	res, err := db.ExecContext(r.Context(), `UPDATE reference_snippets SET title = ? WHERE id = ?`, title, id)
	if err != nil {
		return errDefer
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Error(w, r, 404, "Snippet not found")
		return nil
	}
	var stored any
	if err := db.QueryRowContext(r.Context(), `SELECT title FROM reference_snippets WHERE id = ?`, id).Scan(&stored); err != nil {
		stored = title
	}
	uri := FormatURI("snippet", id)
	result := obj("uri", uri, "id", id, "title", stored)
	s.effect(&uri, "reference_snippet_updated", result)
	httpx.JSON(w, r, 200, result)
	return nil
}

// DELETE /api/refs/snippets/:id
func (s *Service) deleteSnippet(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "id")
	db := s.db("reference_snippets")
	if db == nil {
		return errDefer
	}
	res, err := db.ExecContext(r.Context(), `DELETE FROM reference_snippets WHERE id = ?`, id)
	if err != nil {
		return errDefer
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		uri := FormatURI("snippet", id)
		db.ExecContext(r.Context(), `DELETE FROM reference_links WHERE from_uri = ? OR to_uri = ?`, uri, uri) // Node swallows this one's errors
	}
	prefix := "alma://snippet/" + id
	s.effect(&prefix, "", nil)
	httpx.JSON(w, r, 200, obj("ok", n > 0))
	return nil
}

// POST /api/refs/open
func (s *Service) open(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok || hasSurrogateEscape(body) {
		return errDefer
	}
	u, _ := bstr(b.Val("uri"))
	c, _, valid := ParseURI(u)
	if u == "" || !valid {
		httpx.Error(w, r, 400, "valid uri is required")
		return nil
	}
	var thread any
	if t, isStr := bstr(b.Val("threadId")); isStr {
		thread = t
	}
	// Nothing is written: if Node cannot be told, Node answers instead.
	if s.effect(nil, "reference_open", obj("uri", c, "threadId", thread)) != nil {
		return errDefer
	}
	httpx.JSON(w, r, 200, obj("ok", true))
	return nil
}

// POST /api/refs/unlink
func (s *Service) unlink(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := httpx.JSONBody(r, body, over)
	if !ok || hasSurrogateEscape(body) {
		return errDefer
	}
	fromRaw, toRaw := b.Val("fromUri"), b.Val("toUri")
	if !jsonx.Truthy(fromRaw) || !jsonx.Truthy(toRaw) {
		httpx.Error(w, r, 400, "fromUri and toUri are required")
		return nil
	}
	fs, _ := fromRaw.(string)
	ts, _ := toRaw.(string)
	from, _, okF := ParseURI(fs)
	to, _, okT := ParseURI(ts)
	removed := false
	if okF && okT {
		db := s.db("reference_links")
		if db == nil {
			return errDefer
		}
		res, err := db.ExecContext(r.Context(), `DELETE FROM reference_links WHERE from_uri = ? AND to_uri = ? AND source = 'manual'`, from, to)
		if err != nil {
			return errDefer
		}
		n, _ := res.RowsAffected()
		removed = n > 0
	}
	s.effect(nil, "reference_link_changed", obj("fromUri", fromRaw, "toUri", toRaw, "op", "unlink"))
	httpx.JSON(w, r, 200, obj("ok", removed))
	return nil
}
