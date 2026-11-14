// Package threadlabels is the Go port of the thread-label routes of
// electron/server.ts (/api/thread-labels, the GTD sidebar's labels).
//
// Every write broadcasts labels_updated (data null) on /ws/settings after
// the commit and before the response, like Node's broadcastSettingsSync.
// That needs the Go server to own /ws/settings (the settings group): when
// it does not, the writes defer to Node, which broadcasts to its own
// clients. Node keeps no copy of the labels.
package threadlabels

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/wshub"
)

// Group is the route group's kill-switch name.
const Group = "thread-labels"

var table = &dbrow.Table{Name: "thread_labels", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "name", Name: "name", Kind: dbrow.Text, NotNull: true},
	{Key: "color", Name: "color", Kind: dbrow.Text, NotNull: true},
	{Key: "sortOrder", Name: "sort_order", Kind: dbrow.Int, NotNull: true},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// Service serves the group.
type Service struct {
	DB func() *sql.DB // nil until the database is open
	// Settings is /ws/settings when the Go server owns it, else nil.
	Settings *wshub.Channel
}

// Register adds the group's routes, in Node's order. settings is the Go
// server's /ws/settings channel, or nil when Node serves it.
func Register(r *router.Registry, db func() *sql.DB, settings *wshub.Channel) {
	s := &Service{DB: db, Settings: settings}
	r.Handle(http.MethodGet, "/api/thread-labels", Group, false, s.list)
	r.Handle(http.MethodPost, "/api/thread-labels", Group, true, s.create)
	r.Handle(http.MethodPut, "/api/thread-labels/reorder", Group, true, s.reorder)
	r.Handle(http.MethodGet, "/api/thread-labels/:id", Group, false, s.get)
	r.Handle(http.MethodPut, "/api/thread-labels/:id", Group, true, s.update)
	r.Handle(http.MethodDelete, "/api/thread-labels/:id", Group, false, s.delete)
}

func (s *Service) db() (*sql.DB, error) {
	if s.DB == nil || s.DB() == nil {
		return nil, httpx.ErrDefer
	}
	return s.DB(), nil
}

// writeDB is db() for a write: it also needs the broadcast channel.
func (s *Service) writeDB() (*sql.DB, error) {
	if s.Settings == nil {
		return nil, httpx.ErrDefer
	}
	return s.db()
}

func (s *Service) broadcast() {
	m := jsonx.NewObject()
	m.Set("type", "labels_updated")
	m.Set("data", nil)
	m.Set("timestamp", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	s.Settings.Broadcast(jsonx.Marshal(m), nil)
}

// fail leaves a failed statement to Node: every call is before the
// commit (or is the commit), so nothing was written, and Node's 500 is
// "Failed to <what>: " + better-sqlite3's own message, whose text the
// modernc driver does not reproduce (UNIQUE/CHECK constraint failures,
// SQLITE_BUSY, ...).
func fail(_ http.ResponseWriter, _ *http.Request, _ string, err error) error {
	_ = err
	return httpx.ErrDefer
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	rows, err := table.All(db, `ORDER BY "sort_order" ASC, "created_at" DESC`)
	if err != nil {
		return fail(w, r, "get thread labels", err)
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
		return fail(w, r, "get thread label", err)
	}
	if row == nil {
		httpx.Error(w, r, 404, "Thread label not found")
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
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	if !jsonx.Truthy(in.Val("name")) || !jsonx.Truthy(in.Val("color")) {
		httpx.Error(w, r, 400, "Missing required fields: name and color")
		return nil
	}
	name, ok1 := in.Val("name").(string)
	color, ok2 := in.Val("color").(string)
	if !ok1 || !ok2 {
		return httpx.ErrDefer
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "create thread label", err)
	}
	defer tx.Rollback()
	sortOrder, err := dbrow.NextSortOrder(tx, "thread_labels")
	if err != nil {
		return fail(w, r, "create thread label", err)
	}
	id, now := dbrow.NewID(), dbrow.Now()
	if _, err = tx.Exec(`INSERT INTO "thread_labels" ("id", "name", "color", "sort_order", "created_at", "updated_at") VALUES (?, ?, ?, ?, ?, ?)`,
		id, name, color, sortOrder, now, now); err != nil {
		return fail(w, r, "create thread label", err)
	}
	row, err := table.One(tx, `WHERE "id" = ?`, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return fail(w, r, "create thread label", err)
	}
	s.broadcast()
	httpx.JSON(w, r, 201, row)
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	id := router.Param(r, "id")
	updates, ok := httpx.JSONBody(r, body, over)
	if !ok || updates.Has("id") {
		return httpx.ErrDefer // a body id would rewrite the primary key
	}
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	data := updates.Clone()
	data.Set("updatedAt", dbrow.Now())
	set, args, err := table.UpdateSet(data)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "update thread label", err)
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE "thread_labels" SET `+set+` WHERE "id" = ?`, append(args, id)...)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	var row *jsonx.Object
	if err == nil && n > 0 {
		row, err = table.One(tx, `WHERE "id" = ?`, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return fail(w, r, "update thread label", err)
	}
	if row == nil {
		httpx.Error(w, r, 404, "Thread label not found")
		return nil
	}
	s.broadcast()
	httpx.JSON(w, r, 200, row)
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	id := router.Param(r, "id")
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	res, err := db.ExecContext(r.Context(), `DELETE FROM "thread_labels" WHERE "id" = ?`, id)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	if err != nil {
		return fail(w, r, "delete thread label", err)
	}
	if n == 0 {
		httpx.Error(w, r, 404, "Thread label not found")
		return nil
	}
	s.broadcast()
	httpx.NoContent(w)
	return nil
}

func (s *Service) reorder(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	db, err := s.writeDB()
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
	if err := dbrow.Reorder(r.Context(), db, "thread_labels", ids); err != nil {
		return fail(w, r, "reorder thread labels", err)
	}
	s.broadcast()
	ok200 := jsonx.NewObject()
	ok200.Set("success", true)
	httpx.JSON(w, r, 200, ok200)
	return nil
}
