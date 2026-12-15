// Package customthemes is the Go port of the custom-theme routes of
// electron/server.ts (/api/custom-themes): CRUD over the custom_themes
// table, which Node also reads for backup export. Node keeps no copy.
//
// Every write broadcasts custom_themes_updated (data null) on /ws/settings
// after the commit and before the response, like Node's broadcastSettingsSync.
// That needs the Go server to own /ws/settings: when it does not, writes
// defer to Node so connected clients still receive the broadcast.
package customthemes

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
const Group = "custom-themes"

var table = &dbrow.Table{Name: "custom_themes", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "name", Name: "name", Kind: dbrow.Text, NotNull: true},
	{Key: "displayName", Name: "display_name", Kind: dbrow.Text, NotNull: true},
	{Key: "type", Name: "type", Kind: dbrow.Text, NotNull: true},
	{Key: "base30", Name: "base_30", Kind: dbrow.JSON, NotNull: true},
	{Key: "base16", Name: "base_16", Kind: dbrow.JSON, NotNull: true},
	{Key: "basedOn", Name: "based_on", Kind: dbrow.Text},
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
	r.Handle(http.MethodGet, "/api/custom-themes", Group, false, s.list)
	r.Handle(http.MethodGet, "/api/custom-themes/:id", Group, false, s.get)
	r.Handle(http.MethodPost, "/api/custom-themes", Group, true, s.create)
	r.Handle(http.MethodPut, "/api/custom-themes/:id", Group, true, s.update)
	r.Handle(http.MethodDelete, "/api/custom-themes/:id", Group, false, s.delete)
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
	m.Set("type", "custom_themes_updated")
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

const errType = `type must be "dark" or "light"`

func badType(v any) bool { return v != "dark" && v != "light" }

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	rows, err := table.All(db, `ORDER BY "created_at" DESC`)
	if err != nil {
		return fail(w, r, "get custom themes", err)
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
		return fail(w, r, "get custom theme", err)
	}
	if row == nil {
		httpx.Error(w, r, 404, "Custom theme not found")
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
	for _, k := range []string{"name", "displayName", "type", "base30", "base16"} {
		if !jsonx.Truthy(in.Val(k)) {
			httpx.Error(w, r, 400, "Missing required fields: name, displayName, type, base30, base16")
			return nil
		}
	}
	if badType(in.Val("type")) {
		httpx.Error(w, r, 400, errType)
		return nil
	}
	name, ok := in.Val("name").(string)
	if !ok {
		return httpx.ErrDefer
	}
	row := jsonx.NewObject()
	row.Set("name", name)
	row.Set("displayName", in.Val("displayName"))
	row.Set("type", in.Val("type"))
	row.Set("base30", in.Val("base30"))
	row.Set("base16", in.Val("base16"))
	row.Set("basedOn", in.Val("basedOn")) // basedOn ?? null
	vals := make([]any, 0, len(table.Cols))
	id, now := dbrow.NewID(), dbrow.Now()
	row.Set("createdAt", now)
	row.Set("updatedAt", now)
	for _, c := range table.Cols {
		if c.Key == "id" {
			vals = append(vals, id)
			continue
		}
		v, err := dbrow.ToDriver(c, row.Val(c.Key))
		if err != nil {
			return err
		}
		vals = append(vals, v)
	}

	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "create custom theme", err)
	}
	defer tx.Rollback()
	dup, err := table.One(tx, `WHERE "name" = ?`, name)
	if err != nil {
		return fail(w, r, "create custom theme", err)
	}
	if dup != nil {
		httpx.Error(w, r, 400, "A custom theme with this name already exists")
		return nil
	}
	if _, err := tx.Exec(`INSERT INTO "custom_themes" (`+table.Columns()+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, vals...); err != nil {
		return fail(w, r, "create custom theme", err)
	}
	out, err := table.One(tx, `WHERE "id" = ?`, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		return fail(w, r, "create custom theme", err)
	}
	s.broadcast()
	httpx.JSON(w, r, 201, out)
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	id := router.Param(r, "id")
	updates, ok := httpx.JSONBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		return fail(w, r, "update custom theme", err)
	}
	defer tx.Rollback()
	if n := updates.Val("name"); jsonx.Truthy(n) {
		name, ok := n.(string)
		if !ok {
			return httpx.ErrDefer
		}
		dup, err := table.One(tx, `WHERE "name" = ?`, name)
		if err != nil {
			return fail(w, r, "update custom theme", err)
		}
		if dup != nil && dup.Val("id") != id {
			httpx.Error(w, r, 400, "A custom theme with this name already exists")
			return nil
		}
	}
	if t := updates.Val("type"); jsonx.Truthy(t) && badType(t) {
		httpx.Error(w, r, 400, errType)
		return nil
	}
	// updateCustomTheme: the body never rewrites the key or the creation
	// time; updatedAt is always now.
	data := updates.Clone()
	data.Delete("id")
	data.Delete("createdAt")
	data.Set("updatedAt", dbrow.Now())
	set, args, err := table.UpdateSet(data)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`UPDATE "custom_themes" SET `+set+` WHERE "id" = ?`, append(args, id)...)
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
		return fail(w, r, "update custom theme", err)
	}
	if row == nil {
		httpx.Error(w, r, 404, "Custom theme not found")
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
	res, err := db.ExecContext(r.Context(), `DELETE FROM "custom_themes" WHERE "id" = ?`, id)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	if err != nil {
		return fail(w, r, "delete custom theme", err)
	}
	if n == 0 {
		httpx.Error(w, r, 404, "Custom theme not found")
		return nil
	}
	s.broadcast()
	httpx.NoContent(w)
	return nil
}
