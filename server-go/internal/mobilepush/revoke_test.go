package mobilepush

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func revokeSvc(t *testing.T, ready bool) (*Service, *sql.DB) {
	t.Helper()
	db := routetest.DB(t, schema)
	return &Service{
		DB:     func() *sql.DB { return db },
		Status: func(context.Context) (Status, error) { return Status{Ready: ready}, nil },
		Now:    func() string { return "2026-11-12T00:00:00.000Z" },
	}, db
}

func seed(t *testing.T, db *sql.DB, token string, id, name any, at string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO mobile_push_devices (token, device_id, device_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, token, id, name, at, at); err != nil {
		t.Fatal(err)
	}
}

func dump(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	rows, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			t.Fatal(err)
		}
		out = append(out, a+"="+b)
	}
	return strings.Join(out, ",")
}

func TestRowID(t *testing.T) {
	id, empty := "dev-1", ""
	if got := rowID(device{token: "tok"}); got != "3c8a2a4081e890b6" { // sha256("t:tok")
		t.Fatalf("t:tok -> %s", got)
	}
	if rowID(device{token: "tok", deviceID: &id}) != rowID(device{token: "other", deviceID: &id}) {
		t.Fatal("a device id names the row whatever its token")
	}
	if rowID(device{token: "tok", deviceID: &empty}) != rowID(device{token: "tok"}) {
		t.Fatal("an empty device id is the token's row")
	}
	if len(rowID(device{token: "tok"})) != 16 {
		t.Fatal("16 hex digits")
	}
}

func TestRevokePhoneGroups(t *testing.T) {
	ctx := context.Background()
	s, db := revokeSvc(t, true)
	seed(t, db, "t1", "dev-1", "iPhone", "2026-01-01")
	seed(t, db, "t2", "dev-1", "iPhone old", "2026-01-02")
	seed(t, db, "t3", nil, "iPad", "2026-01-03")
	seed(t, db, "t4", nil, "iPad", "2026-01-04")
	seed(t, db, "t5", "dev-2", "iPad", "2026-01-05")
	seed(t, db, "t6", nil, nil, "2026-01-06")
	seed(t, db, "t7", nil, nil, "2026-01-07")
	id1 := "dev-1"
	if removed, revocable, err := s.RevokePhone(ctx, "nope"); err != nil || removed || revocable {
		t.Fatalf("unknown: %v %v %v", removed, revocable, err)
	}
	if removed, revocable, err := s.RevokePhone(ctx, rowID(device{token: "x", deviceID: &id1})); err != nil || !removed || !revocable {
		t.Fatalf("dev-1: %v %v %v", removed, revocable, err)
	}
	// Without a device id: same token or same name, never a row with an id.
	if removed, revocable, err := s.RevokePhone(ctx, rowID(device{token: "t3"})); err != nil || !removed || revocable {
		t.Fatalf("t3: %v %v %v", removed, revocable, err)
	}
	// A nameless row takes only itself.
	if removed, _, err := s.RevokePhone(ctx, rowID(device{token: "t6"})); err != nil || !removed {
		t.Fatalf("t6: %v %v", removed, err)
	}
	if got := dump(t, db, `SELECT token, IFNULL(device_id, '-') FROM mobile_push_devices ORDER BY token`); got != "t5=dev-2,t7=-" {
		t.Fatal(got)
	}
	if got := dump(t, db, `SELECT key, IFNULL(device_name, '-') || '@' || revoked_at FROM mobile_revoked_devices ORDER BY key`); got != "device:dev-1=iPhone old@2026-11-12T00:00:00.000Z,token:t3=iPad@2026-11-12T00:00:00.000Z,token:t4=iPad@2026-11-12T00:00:00.000Z,token:t6=-@2026-11-12T00:00:00.000Z" {
		t.Fatal(got)
	}
}

func TestRevokePhoneDefers(t *testing.T) {
	s, db := revokeSvc(t, false)
	seed(t, db, "t1", nil, nil, "2026-01-01")
	if _, _, err := s.RevokePhone(context.Background(), rowID(device{token: "t1"})); !errors.Is(err, errDefer) {
		t.Fatalf("not ready: %v", err)
	}
	if got := dump(t, db, `SELECT token, created_at FROM mobile_push_devices`); got != "t1=2026-01-01" {
		t.Fatal(got)
	}
	if _, _, err := (&Service{}).RevokePhone(context.Background(), "x"); !errors.Is(err, errDefer) {
		t.Fatalf("no DB: %v", err)
	}
}
