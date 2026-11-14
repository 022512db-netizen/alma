// Package computeruse is /api/computer-use in electron/server.ts: the
// per-app approval gate (approvals, check_approval) and the opt-in action
// log (Service), and the routes that drive the Swift helper daemon
// (Driver, driver.go).
//
// Values are bound as better-sqlite3 binds them only where that is plain (a
// string into a TEXT column, an integer into an INTEGER one, null); any
// other type, which better-sqlite3 throws on or coerces, leaves the request
// to Node.
package computeruse

import (
	"context"
	"database/sql"
	"math"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group name.
const Group = "computer-use"

// Service holds the database and the stored settings.
type Service struct {
	DB       func() *sql.DB
	Settings func(ctx context.Context) (*jsonx.Object, error)
}

// Register adds the routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/computer-use/approvals", Group, false, s.listApprovals)
	r.Handle(http.MethodPost, "/api/computer-use/approvals", Group, true, s.approve)
	r.Handle(http.MethodDelete, "/api/computer-use/approvals/:bundle", Group, false, s.revoke)
	r.Handle(http.MethodGet, "/api/computer-use/check_approval", Group, false, s.checkApproval)
	r.Handle(http.MethodGet, "/api/computer-use/action_log", Group, false, s.listLog)
	r.Handle(http.MethodPost, "/api/computer-use/action_log", Group, true, s.logAction)
}

func (s *Service) db() (*sql.DB, error) {
	if s.DB == nil || s.DB() == nil {
		return nil, httpx.ErrDefer
	}
	return s.DB(), nil
}

// settings is parseStoredSettings(getSettings()): {} with no row.
func (s *Service) settings(ctx context.Context) (*jsonx.Object, error) {
	if s.Settings == nil {
		return nil, httpx.ErrDefer
	}
	st, err := s.Settings(ctx)
	if err != nil {
		return nil, httpx.ErrDefer
	}
	if st == nil {
		st = jsonx.NewObject()
	}
	return st, nil
}

func body(r *http.Request, b []byte, over bool) (*jsonx.Object, error) {
	if len(b) == 0 && !over {
		return jsonx.NewObject(), nil
	}
	o, ok := httpx.JSONBody(r, b, over)
	if !ok {
		return nil, httpx.ErrDefer
	}
	return o, nil
}

// query is Express's simple parser for single-valued keys.
func query(r *http.Request) (map[string]string, bool) {
	vals, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, false
	}
	out := map[string]string{}
	for k, v := range vals {
		if len(v) != 1 || !utf8.ValidString(k) || !utf8.ValidString(v[0]) {
			return nil, false
		}
		out[k] = v[0]
	}
	return out, true
}

func errJSON(w http.ResponseWriter, r *http.Request, status int, msg string) error {
	o := jsonx.NewObject()
	o.Set("error", msg)
	httpx.JSON(w, r, status, o)
	return nil
}

// cell is a column value as better-sqlite3 returns it; ok=false for a BLOB
// or an integer past 2^53.
func cell(v any) (any, bool) {
	switch x := v.(type) {
	case nil, string, float64:
		return x, true
	case int64:
		if x > 1<<53 || x < -(1<<53) {
			return nil, false
		}
		return float64(x), true
	}
	return nil, false
}

// optString is `v ?? null` bound into a TEXT column.
func optString(o *jsonx.Object, k string) (any, bool) {
	switch x := o.Val(k).(type) {
	case nil:
		return nil, true
	case string:
		return x, true
	}
	return nil, false
}

// optInt is `v ?? null` (or ?? def) bound into an INTEGER column.
func optInt(o *jsonx.Object, k string, def any) (any, bool) {
	v, present := o.Get(k)
	if !present || v == nil {
		return def, true
	}
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		return nil, false
	}
	return int64(f), true
}

// approval is a computer_use_app_approvals row as Node maps it.
func scanApprovals(rows *sql.Rows) ([]any, error) {
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		var bundle, name, approved, revoked, uses, last any
		if err := rows.Scan(&bundle, &name, &approved, &revoked, &uses, &last); err != nil {
			return nil, httpx.ErrDefer
		}
		o := jsonx.NewObject()
		for _, kv := range []struct {
			k string
			v any
		}{{"bundleId", bundle}, {"appName", name}, {"approvedAt", approved}, {"revokedAt", revoked}, {"useCount", uses}, {"lastUsedAt", last}} {
			c, ok := cell(kv.v)
			if !ok {
				return nil, httpx.ErrDefer
			}
			o.Set(kv.k, c)
		}
		out = append(out, o)
	}
	if rows.Err() != nil {
		return nil, httpx.ErrDefer
	}
	return out, nil
}

const approvalCols = "bundle_id, app_name, approved_at, revoked_at, use_count, last_used_at"

func (s *Service) listApprovals(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(r.Context(), "SELECT "+approvalCols+" FROM computer_use_app_approvals ORDER BY approved_at DESC")
	if err != nil {
		return httpx.ErrDefer
	}
	list, err := scanApprovals(rows)
	if err != nil {
		return err
	}
	o := jsonx.NewObject()
	o.Set("approvals", list)
	httpx.JSON(w, r, 200, o)
	return nil
}

const approveSQL = `INSERT INTO computer_use_app_approvals (bundle_id, app_name, approved_at, revoked_at, use_count, last_used_at)
                 VALUES (?, ?, ?, NULL, 0, NULL)
                 ON CONFLICT(bundle_id) DO UPDATE SET approved_at = excluded.approved_at, revoked_at = NULL, app_name = COALESCE(excluded.app_name, app_name)`

func (s *Service) approve(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	o, err := body(r, b, over)
	if err != nil {
		return err
	}
	bundle := o.Val("bundle_id")
	if !jsonx.Truthy(bundle) {
		return errJSON(w, r, 400, "bundle_id required")
	}
	bs, ok := bundle.(string)
	if !ok {
		return httpx.ErrDefer
	}
	name, ok := optString(o, "app_name")
	if !ok {
		return httpx.ErrDefer
	}
	if _, err := db.ExecContext(r.Context(), approveSQL, bs, name, dbrow.Now()); err != nil {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("approved", true)
	out.Set("bundle_id", bs)
	httpx.JSON(w, r, 200, out)
	return nil
}

func (s *Service) revoke(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	bundle := router.Param(r, "bundle")
	if _, err := db.ExecContext(r.Context(), `UPDATE computer_use_app_approvals SET revoked_at = ? WHERE bundle_id = ?`, dbrow.Now(), bundle); err != nil {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("revoked", true)
	out.Set("bundle_id", bundle)
	httpx.JSON(w, r, 200, out)
	return nil
}

const bumpSQL = `UPDATE computer_use_app_approvals SET use_count = use_count + 1, last_used_at = ? WHERE bundle_id = ?`

func (s *Service) checkApproval(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	q, ok := query(r)
	if !ok {
		return httpx.ErrDefer
	}
	bundle := q["bundle"]
	var appName any
	if q["app_name"] != "" {
		appName = q["app_name"]
	}
	if bundle == "" {
		return errJSON(w, r, 400, "bundle required")
	}
	st, err := s.settings(r.Context())
	if err != nil {
		return err
	}
	strict := st.Val("computerUseStrictApproval") == true
	rows, err := db.QueryContext(r.Context(), "SELECT "+approvalCols+" FROM computer_use_app_approvals WHERE bundle_id = ?", bundle)
	if err != nil {
		return httpx.ErrDefer
	}
	list, err := scanApprovals(rows)
	if err != nil {
		return err
	}
	out := jsonx.NewObject()
	now := dbrow.Now()
	if len(list) > 0 {
		row := list[0].(*jsonx.Object)
		if jsonx.Truthy(row.Val("approvedAt")) && !jsonx.Truthy(row.Val("revokedAt")) {
			if _, err := db.ExecContext(r.Context(), bumpSQL, now, bundle); err != nil {
				return httpx.ErrDefer
			}
			out.Set("approved", true)
			out.Set("strict_mode", strict)
			httpx.JSON(w, r, 200, out)
			return nil
		}
	}
	if !strict {
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			return httpx.ErrDefer
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(r.Context(), approveSQL, bundle, appName, now); err != nil {
			return httpx.ErrDefer
		}
		if _, err := tx.ExecContext(r.Context(), bumpSQL, now, bundle); err != nil {
			return httpx.ErrDefer
		}
		if tx.Commit() != nil {
			return httpx.ErrDefer
		}
		out.Set("approved", true)
		out.Set("auto_approved", true)
		out.Set("strict_mode", false)
		httpx.JSON(w, r, 200, out)
		return nil
	}
	out.Set("approved", false)
	out.Set("strict_mode", true)
	httpx.JSON(w, r, 200, out)
	return nil
}

// logLimit is Math.min(Number(req.query.limit) || 100, 1000), when it is an
// integer (a fractional or -Infinity LIMIT is a SQLite error in Node).
func logLimit(r *http.Request) (int64, bool) {
	q, ok := query(r)
	if !ok {
		return 0, false
	}
	n := 100.0
	if v, has := q["limit"]; has {
		if f := jsonx.StringToNumber(v); f != 0 && !math.IsNaN(f) {
			n = f
		}
	}
	n = math.Min(n, 1000)
	if math.IsInf(n, 0) || n != math.Trunc(n) {
		return 0, false
	}
	return int64(n), true
}

func (s *Service) listLog(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	limit, ok := logLimit(r)
	if !ok {
		return httpx.ErrDefer
	}
	rows, err := db.QueryContext(r.Context(), `SELECT id, logged_at, tool_name, bundle_id, pid, args_json, duration_ms, screenshot_sha, error_code
		FROM computer_use_action_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return httpx.ErrDefer
	}
	defer rows.Close()
	entries := []any{}
	for rows.Next() {
		var id, at, tool, bundle, pid, args, dur, sha, code any
		if err := rows.Scan(&id, &at, &tool, &bundle, &pid, &args, &dur, &sha, &code); err != nil {
			return httpx.ErrDefer
		}
		o := jsonx.NewObject()
		for _, kv := range []struct {
			k string
			v any
		}{{"id", id}, {"loggedAt", at}, {"toolName", tool}, {"bundleId", bundle}, {"pid", pid}, {"args", args}, {"durationMs", dur}, {"screenshotSha", sha}, {"errorCode", code}} {
			c, ok := cell(kv.v)
			if !ok {
				return httpx.ErrDefer
			}
			if kv.k == "args" {
				// JSON.parse(r.args_json || 'null')
				text, _ := c.(string)
				if c != nil && !isString(c) {
					return httpx.ErrDefer
				}
				if text == "" {
					text = "null"
				}
				p, err := jsonx.Parse([]byte(text))
				if err != nil || strings.HasPrefix(text, "\xef\xbb\xbf") {
					return httpx.ErrDefer
				}
				c = p
			}
			o.Set(kv.k, c)
		}
		entries = append(entries, o)
	}
	if rows.Err() != nil {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("entries", entries)
	httpx.JSON(w, r, 200, out)
	return nil
}

func isString(v any) bool { _, ok := v.(string); return ok }

func (s *Service) logAction(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	st, err := s.settings(r.Context())
	if err != nil {
		return err
	}
	if st.Val("computerUseActionLogging") != true {
		out := jsonx.NewObject()
		out.Set("logged", false)
		out.Set("reason", "logging_disabled")
		httpx.JSON(w, r, 200, out)
		return nil
	}
	o, err := body(r, b, over)
	if err != nil {
		return err
	}
	tool, ok := o.Val("tool_name").(string)
	if !ok {
		return httpx.ErrDefer
	}
	args, present := o.Get("args")
	if !present {
		return httpx.ErrDefer // JSON.stringify(undefined): a NOT NULL failure
	}
	bundle, ok1 := optString(o, "bundle_id")
	sha, ok2 := optString(o, "screenshot_sha")
	code, ok3 := optString(o, "error_code")
	pid, ok4 := optInt(o, "pid", nil)
	dur, ok5 := optInt(o, "duration_ms", int64(0))
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		return httpx.ErrDefer
	}
	if _, err := db.ExecContext(r.Context(), `INSERT INTO computer_use_action_log (logged_at, tool_name, bundle_id, pid, args_json, duration_ms, screenshot_sha, error_code)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, dbrow.Now(), tool, bundle, pid, jsonx.MarshalString(args), dur, sha, code); err != nil {
		return httpx.ErrDefer
	}
	out := jsonx.NewObject()
	out.Set("logged", true)
	httpx.JSON(w, r, 200, out)
	return nil
}
