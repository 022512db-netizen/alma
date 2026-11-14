// Package prompts is the Go port of the quick-prompts routes of
// electron/server.ts (/api/prompts, getPrompts … reorderPrompts) over the
// prompts table Node also reads (references, backup export/import).
//
// A prompt whose content carries an inline reference (`](alma://`) stays
// with Node: indexing it needs the reference extractor
// (indexBodyReferences); without one, the index step is the single DELETE
// this port runs in the same transaction.
package prompts

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "prompts"

var table = &dbrow.Table{Name: "prompts", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "name", Name: "name", Kind: dbrow.Text, NotNull: true},
	{Key: "content", Name: "content", Kind: dbrow.Text, NotNull: true},
	{Key: "sortOrder", Name: "sort_order", Kind: dbrow.Int, NotNull: true},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// Service serves the group.
type Service struct {
	DB func() *sql.DB // nil until the database is open
}

// Register adds the group's routes, in Node's order.
func Register(r *router.Registry, db func() *sql.DB) {
	s := &Service{DB: db}
	r.Handle(http.MethodGet, "/api/prompts", Group, false, s.list)
	r.Handle(http.MethodPost, "/api/prompts", Group, true, s.create)
	r.Handle(http.MethodPut, "/api/prompts/reorder", Group, true, s.reorder)
	r.Handle(http.MethodGet, "/api/prompts/:id", Group, false, s.get)
	r.Handle(http.MethodPut, "/api/prompts/:id", Group, true, s.update)
	r.Handle(http.MethodDelete, "/api/prompts/:id", Group, false, s.delete)
}

func (s *Service) db() (*sql.DB, error) {
	if s.DB == nil || s.DB() == nil {
		return nil, httpx.ErrDefer
	}
	return s.DB(), nil
}

// fail answers a 500 like Node's catch blocks, or defers.
// fail leaves a failed statement to Node: every call is before the
// commit (or is the commit), so nothing was written, and Node's 500 is
// "Failed to <what>: " + better-sqlite3's own message, whose text the
// modernc driver does not reproduce (UNIQUE/CHECK constraint failures,
// SQLITE_BUSY, ...).
func fail(_ http.ResponseWriter, _ *http.Request, _ string, err error) error {
	_ = err
	return httpx.ErrDefer
}

func refURI(id string) string { return "alma://prompt/" + dbrow.EncodeReferenceSegment(id) }

// hasRefs is the test indexBodyReferences makes before extracting.
func hasRefs(content string) bool { return strings.Contains(content, "](alma://") }

// clearBodyRefs is indexBodyReferences for content without references
// (errors are swallowed there too).
func clearBodyRefs(tx *sql.Tx, id string) {
	_, _ = tx.Exec(`DELETE FROM reference_links WHERE from_uri = ? AND source = 'body'`, refURI(id))
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	rows, err := table.All(db, `ORDER BY "sort_order" ASC, "created_at" DESC`)
	if err != nil {
		return fail(w, r, "get prompts", err)
	}
	httpx.JSON(w, r, 200, rows)
	return nil
}

func (s *Service) get(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "id")
	db, err := s.db()
	if err != nil {
		return err
	}
	row, err := table.One(db, `WHERE "id" = ?`, id)
	if err != nil {
		return fail(w, r, "get prompt", err)
	}
	if row == nil {
		httpx.Error(w, r, 404, "Prompt not found")
		return nil
	}
	httpx.JSON(w, r, 200, row)
	return nil
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	if !jsonx.Truthy(in.Val("name")) || !jsonx.Truthy(in.Val("content")) {
		httpx.Error(w, r, 400, "Missing required fields: name and content")
		return nil
	}
	name, ok1 := in.Val("name").(string)
	content, ok2 := in.Val("content").(string)
	if !ok1 || !ok2 {
		return httpx.ErrDefer
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "create prompt", err)
	}
	defer tx.Rollback()
	existing, err := table.One(tx, `WHERE "name" = ?`, name)
	if err != nil {
		return fail(w, r, "create prompt", err)
	}
	if existing != nil {
		httpx.Error(w, r, 400, "A prompt with this name already exists")
		return nil
	}
	if hasRefs(content) {
		return httpx.ErrDefer
	}
	sortOrder, err := dbrow.NextSortOrder(tx, "prompts")
	if err != nil {
		return fail(w, r, "create prompt", err)
	}
	id, now := dbrow.NewID(), dbrow.Now()
	if _, err = tx.Exec(`INSERT INTO "prompts" ("id", "name", "content", "sort_order", "created_at", "updated_at") VALUES (?, ?, ?, ?, ?, ?)`,
		id, name, content, sortOrder, now, now); err != nil {
		return fail(w, r, "create prompt", err)
	}
	row, err := table.One(tx, `WHERE "id" = ?`, id)
	if err != nil {
		return fail(w, r, "create prompt", err)
	}
	clearBodyRefs(tx, id)
	if err := tx.Commit(); err != nil {
		return fail(w, r, "create prompt", err)
	}
	httpx.JSON(w, r, 201, row)
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	id := router.Param(r, "id")
	updates, ok := httpx.JSONBody(r, body, over)
	if !ok || updates.Has("id") {
		return httpx.ErrDefer // a body id would rewrite the primary key
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "update prompt", err)
	}
	defer tx.Rollback()
	if n := updates.Val("name"); jsonx.Truthy(n) {
		name, ok := n.(string)
		if !ok {
			return httpx.ErrDefer
		}
		dup, err := table.One(tx, `WHERE "name" = ?`, name)
		if err != nil {
			return fail(w, r, "update prompt", err)
		}
		if dup != nil && dup.Val("id") != id {
			httpx.Error(w, r, 400, "A prompt with this name already exists")
			return nil
		}
	}
	data := updates.Clone()
	data.Set("updatedAt", dbrow.Now())
	set, args, err := table.UpdateSet(data)
	if err != nil {
		return err
	}
	cur, err := table.One(tx, `WHERE "id" = ?`, id)
	if err != nil {
		return fail(w, r, "update prompt", err)
	}
	if cur == nil {
		httpx.Error(w, r, 404, "Prompt not found")
		return nil
	}
	content, _ := cur.Val("content").(string)
	if c, ok := data.Get("content"); ok {
		content = c.(string) // UpdateSet accepted only a string
	}
	if hasRefs(content) {
		return httpx.ErrDefer
	}
	if _, err := tx.Exec(`UPDATE "prompts" SET `+set+` WHERE "id" = ?`, append(args, id)...); err != nil {
		return fail(w, r, "update prompt", err)
	}
	row, err := table.One(tx, `WHERE "id" = ?`, id)
	if err != nil {
		return fail(w, r, "update prompt", err)
	}
	clearBodyRefs(tx, id)
	if err := tx.Commit(); err != nil {
		return fail(w, r, "update prompt", err)
	}
	httpx.JSON(w, r, 200, row)
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "id")
	db, err := s.db()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "delete prompt", err)
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM "prompts" WHERE "id" = ?`, id)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	if err != nil {
		return fail(w, r, "delete prompt", err)
	}
	if n > 0 {
		uri := refURI(id)
		_, _ = tx.Exec(`DELETE FROM reference_links WHERE from_uri = ? OR to_uri = ?`, uri, uri)
	}
	if err := tx.Commit(); err != nil {
		return fail(w, r, "delete prompt", err)
	}
	if n == 0 {
		httpx.Error(w, r, 404, "Prompt not found")
		return nil
	}
	httpx.NoContent(w)
	return nil
}

func (s *Service) reorder(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	db, err := s.db()
	if err != nil {
		return err
	}
	ids, isArr, err := dbrow.ReorderIDs(in)
	if err != nil {
		return err
	}
	if !isArr {
		httpx.Error(w, r, 400, "orderedIds must be an array")
		return nil
	}
	if err := dbrow.Reorder(r.Context(), db, "prompts", ids); err != nil {
		return fail(w, r, "reorder prompts", err)
	}
	ok200 := jsonx.NewObject()
	ok200.Set("success", true)
	httpx.JSON(w, r, 200, ok200)
	return nil
}
