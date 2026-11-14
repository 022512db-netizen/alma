// B50: POST /api/project-suggestions/:id/dismiss and …/accept in Go
// (electron/threadBrief/api.ts, projects.ts dismissSuggestion and
// acceptSuggestion).
//
// Both rewrite the suggestion row the way persist() does (putProjectSuggestion
// with JSON.stringify of the parsed thread ids and draft) and broadcast
// project_suggestion_updated on /ws/threads. Accept also finds or creates the
// project, writes its confirmed card and name, links the threads
// (updateThread with skipUpdatedAt, each one broadcast as thread_updated) and
// broadcasts workspaces_updated; those writes are hooks into the workspaces
// and threads packages, wired in server.go.
//
// Node keeps: a body express.json would refuse or that is not a JSON object;
// a stored row JavaScript would coerce or throw on (a draft that is not an
// object, draft fields that are not strings, thread ids that are not an
// array of strings, a reason or timestamp that is not text); requested
// thread ids that are not strings (String() coercion); a location that is
// not absolute, or a folder Go cannot create (Node's error text); a cut
// through a surrogate pair.
package threadbriefs

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// AcceptHooks are accept's writes outside project_suggestions.
type AcceptHooks struct {
	// ThreadExists is !!databaseService.getThreadById(id).
	ThreadExists func(ctx context.Context, id string) (bool, error)
	// ProjectAt is the first workspace (newest first, archived left out,
	// hidden and worktrees included) whose path is location, else a new
	// one createWorkspace({ path: location, name }) inserts; it returns
	// the id.
	ProjectAt func(ctx context.Context, location, name string) (string, error)
	// ConfirmCard is updateWorkspace(id, { projectCard: card, name }).
	ConfirmCard func(ctx context.Context, id, card, name string) error
	// LinkThread is updateThread(id, { workspaceId }, { skipUpdatedAt })
	// followed by getThreadById: the row to broadcast (nil when gone).
	LinkThread func(ctx context.Context, id, workspaceID string) (*jsonx.Object, error)
}

func (s *Service) registerB50(r *router.Registry) {
	r.Handle(http.MethodPost, "/api/project-suggestions/:id/dismiss", SuggestionsGroup, true, s.dismiss)
	r.Handle(http.MethodPost, "/api/project-suggestions/:id/accept", SuggestionsGroup, true, s.accept)
}

func nowISO() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// stored is a suggestion row as projects.ts reads it, plus what persist()
// needs to write it back.
type stored struct {
	sug       *jsonx.Object
	status    any
	signature string
}

// loadSuggestion reads the :id row; nil (no error) when there is none.
func loadSuggestion(ctx context.Context, db *sql.DB, id string) (*stored, error) {
	row := db.QueryRowContext(ctx, `SELECT `+suggestionCols+`, signature FROM project_suggestions WHERE id = ?`, id)
	var sig any
	sc := scanWith{row: row, extra: &sig}
	o, err := rowToSuggestion(&sc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, httpx.ErrDefer
	}
	sigStr, ok := sig.(string)
	if !ok {
		return nil, httpx.ErrDefer
	}
	// persist() binds these back into NOT NULL / text columns: only the
	// shapes that round-trip unchanged are written from Go.
	if _, ok := o.Val("reason").(string); !ok {
		return nil, httpx.ErrDefer
	}
	if _, ok := o.Val("createdAt").(string); !ok {
		return nil, httpx.ErrDefer
	}
	switch o.Val("workspaceId").(type) {
	case nil, string:
	default:
		return nil, httpx.ErrDefer
	}
	return &stored{sug: o, status: o.Val("status"), signature: sigStr}, nil
}

// scanWith scans the suggestion columns and one more.
type scanWith struct {
	row   *sql.Row
	extra *any
}

func (s *scanWith) Scan(dest ...any) error { return s.row.Scan(append(dest, s.extra)...) }

// persist is projects.ts persist(): putProjectSuggestion's upsert.
func persist(ctx context.Context, db *sql.DB, sug *jsonx.Object, signature string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO project_suggestions (id, kind, workspace_id, thread_ids, draft, reason, status, signature, created_at, updated_at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                 ON CONFLICT(id) DO UPDATE SET kind=excluded.kind, workspace_id=excluded.workspace_id, thread_ids=excluded.thread_ids, draft=excluded.draft,
                 reason=excluded.reason, status=excluded.status, signature=excluded.signature, updated_at=excluded.updated_at`,
		sug.Val("id"), sug.Val("kind"), sug.Val("workspaceId"), jsonx.MarshalString(sug.Val("threadIds")), jsonx.MarshalString(sug.Val("draft")),
		sug.Val("reason"), sug.Val("status"), signature, sug.Val("createdAt"), sug.Val("updatedAt"))
	return err
}

// reqBody is req.body as these handlers read it: {} without a body, the
// parsed object with one; ok=false defers.
func reqBody(r *http.Request, body []byte, over bool) (*jsonx.Object, bool) {
	if len(body) == 0 && !over {
		return jsonx.NewObject(), true
	}
	if loneSurrogate.Match(body) {
		return nil, false
	}
	return httpx.JSONBody(r, body, over)
}

func (s *Service) suggestionWrites() (*sql.DB, error) {
	if s.ThreadSync == nil {
		return nil, httpx.ErrDefer
	}
	return s.db()
}

func (s *Service) sync(ctx context.Context, typ string, data any) {
	if err := s.ThreadSync(ctx, typ, data); err != nil {
		log.Printf("[thread-briefs] broadcast %s: %v", typ, err)
	}
}

func (s *Service) dismiss(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.suggestionWrites()
	if err != nil {
		return err
	}
	if _, ok := reqBody(r, body, over); !ok {
		return httpx.ErrDefer
	}
	ctx := r.Context()
	st, err := loadSuggestion(ctx, db, router.Param(r, "id"))
	if err != nil {
		return err
	}
	if st == nil {
		httpx.Error(w, r, 404, "not found")
		return nil
	}
	if st.status == "accepted" {
		httpx.Error(w, r, 409, "suggestion already accepted")
		return nil
	}
	sug := st.sug.Clone()
	sug.Set("status", "dismissed")
	sug.Set("updatedAt", nowISO())
	if err := persist(ctx, db, sug, st.signature); err != nil {
		return httpx.ErrDefer
	}
	s.sync(context.WithoutCancel(ctx), "project_suggestion_updated", sug)
	log.Printf("[thread-briefs-b50] dismissed suggestion %s in Go", router.Param(r, "id"))
	httpx.JSON(w, r, 200, sug)
	return nil
}

// strList is a value read as string[]; ok=false when it is not one.
func strList(v any) ([]string, bool) {
	a, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(a))
	for _, x := range a {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func (s *Service) accept(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.suggestionWrites()
	if err != nil {
		return err
	}
	h := s.Accept
	if h == nil || h.ThreadExists == nil || h.ProjectAt == nil || h.ConfirmCard == nil || h.LinkThread == nil {
		return httpx.ErrDefer
	}
	in, ok := reqBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	ctx := r.Context()
	id := router.Param(r, "id")
	st, err := loadSuggestion(ctx, db, id)
	if err != nil {
		return err
	}
	conflict := func() error {
		httpx.Error(w, r, 409, "could not accept this suggestion")
		return nil
	}
	if st == nil || st.status == "accepted" {
		return conflict()
	}
	draft, ok := jsonx.AsObject(st.sug.Val("draft"))
	if !ok {
		return httpx.ErrDefer // suggestion.draft.name throws (or reads a primitive)
	}
	draftStr := func(k string) (string, bool) {
		v, ok := draft.Val(k).(string)
		return v, ok
	}

	// The requested ids, else the suggestion's (input.threadIds?.length).
	var ids []string
	if v := in.Val("threadIds"); v != nil {
		if _, isArr := v.([]any); isArr {
			l, ok := strList(v)
			if !ok {
				return httpx.ErrDefer // .map(String) coerces
			}
			ids = l
		}
	}
	if len(ids) == 0 {
		l, ok := strList(st.sug.Val("threadIds"))
		if !ok {
			return httpx.ErrDefer
		}
		ids = l
	}
	var threadIDs []string
	for _, tid := range ids {
		ok, err := h.ThreadExists(ctx, tid)
		if err != nil {
			return httpx.ErrDefer
		}
		if ok {
			threadIDs = append(threadIDs, tid)
		}
	}
	if len(threadIDs) == 0 {
		return conflict()
	}

	pickText := func(k string, max int) (string, error) {
		v, ok := cleanText(in.Val(k), max)
		if !ok {
			return "", httpx.ErrDefer
		}
		if v != "" {
			return v, nil
		}
		d, ok := draftStr(k)
		if !ok {
			return "", httpx.ErrDefer
		}
		return d, nil
	}
	name, err := pickText("name", 120)
	if err != nil {
		return err
	}
	brief, err := pickText("brief", 2000)
	if err != nil {
		return err
	}
	focus, err := pickText("focus", 500)
	if err != nil {
		return err
	}

	workspaceID, _ := st.sug.Val("workspaceId").(string)
	if workspaceID == "" {
		if st.sug.Val("workspaceId") != nil {
			return httpx.ErrDefer // an empty string id is falsy in JS but stored
		}
		location, err := pickText("location", 1000)
		if err != nil {
			return err
		}
		if location == "" {
			return conflict()
		}
		if !filepath.IsAbs(location) || filepath.Clean(location) != location {
			return httpx.ErrDefer // mkdirSync resolves against Node's cwd; the stored path stays raw
		}
		if err := os.MkdirAll(location, 0o777); err != nil {
			return httpx.ErrDefer // Node's 500 carries its own error text
		}
		workspaceID, err = h.ProjectAt(ctx, location, name)
		if err != nil {
			return httpx.ErrDefer
		}
	}

	wctx := context.WithoutCancel(ctx)
	now := nowISO()
	card := jsonx.NewObject()
	card.Set("brief", brief)
	card.Set("focus", focus)
	card.Set("resume", []any{})
	card.Set("updatedAt", now)
	card.Set("confirmedAt", now)
	if err := h.ConfirmCard(wctx, workspaceID, jsonx.MarshalString(card), name); err != nil {
		return err
	}
	for _, tid := range threadIDs {
		row, err := h.LinkThread(wctx, tid, workspaceID)
		if err != nil {
			return err
		}
		if row != nil {
			s.sync(wctx, "thread_updated", row)
		}
	}
	linked := make([]any, len(threadIDs))
	for i, t := range threadIDs {
		linked[i] = t
	}
	sug := st.sug.Clone()
	sug.Set("status", "accepted")
	sug.Set("workspaceId", workspaceID)
	sug.Set("threadIds", linked)
	sug.Set("updatedAt", now)
	if err := persist(wctx, db, sug, st.signature); err != nil {
		return err
	}
	s.sync(wctx, "project_suggestion_updated", sug)
	s.sync(wctx, "workspaces_updated", jsonx.NewObject())
	log.Printf("[thread-briefs-b50] accepted suggestion %s in Go", id)
	out := jsonx.NewObject()
	out.Set("workspaceId", workspaceID)
	out.Set("linkedThreadIds", linked)
	httpx.JSON(w, r, 200, out)
	return nil
}
