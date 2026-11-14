// Package usage is the Go port of GET /api/usage/migration-status: the
// single usage_migration_status row as a progress report.
//
// GET /api/usage/stats is in stats.go (B53); POST
// /api/usage/start-migration and the startup run are in migrate.go (B55).
package usage

import (
	"database/sql"
	"errors"
	"math"
	"net/http"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

// Group is the route group's kill-switch name.
const Group = "usage"

// Register adds the group's route.
func Register(r *router.Registry, db func() *sql.DB) {
	r.Handle(http.MethodGet, "/api/usage/migration-status", Group, false, func(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
		d := db()
		if d == nil {
			return httpx.ErrDefer
		}
		out, err := Status(d)
		if err != nil {
			return httpx.ErrDefer
		}
		httpx.JSON(w, r, 200, out)
		return nil
	})
}

// Status is getUsageMigrationStatus's response.
func Status(db *sql.DB) (*jsonx.Object, error) {
	if ok, err := store.TableExists(db, "usage_migration_status"); err != nil || !ok {
		return nil, httpx.ErrDefer // Node's 500 carries the driver's message
	}
	var status, total, migrated, started, completed, errMsg any
	err := db.QueryRow(`SELECT "status", "total_count", "migrated_count", "started_at", "completed_at", "error_message" FROM "usage_migration_status" WHERE "id" = 1`).
		Scan(&status, &total, &migrated, &started, &completed, &errMsg)
	out := jsonx.NewObject()
	if errors.Is(err, sql.ErrNoRows) {
		out.Set("status", "pending")
		out.Set("progress", 0)
		out.Set("total", 0)
		out.Set("percentage", 0)
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, v := range []any{status, started, completed, errMsg} {
		if _, ok := v.(string); v != nil && !ok {
			return nil, httpx.ErrDefer
		}
	}
	tot, ok1 := num(total)
	mig, ok2 := num(migrated)
	if !ok1 || !ok2 {
		return nil, httpx.ErrDefer
	}
	var pct float64
	totN, migN := 0.0, 0.0
	if tot != nil {
		totN = *tot
	}
	if mig != nil {
		migN = *mig
	}
	if totN > 0 {
		pct = migN / totN * 100
	}
	out.Set("status", status)
	out.Set("progress", ptr(mig))
	out.Set("total", ptr(tot))
	out.Set("percentage", jsRound(pct*10)/10)
	out.Set("startedAt", started)
	out.Set("completedAt", completed)
	out.Set("error", errMsg)
	return out, nil
}

func num(v any) (*float64, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case int64:
		f := float64(x)
		return &f, true
	case float64:
		return &x, true
	}
	return nil, false
}

func ptr(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// jsRound is Math.round: ties toward +Infinity.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		f++
	}
	return f
}
