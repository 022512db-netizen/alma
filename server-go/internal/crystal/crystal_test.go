package crystal

import (
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL);
CREATE TABLE crystal_bundles (id TEXT PRIMARY KEY, name TEXT, thread_id TEXT NOT NULL, anchor_ids TEXT NOT NULL, created_at TEXT NOT NULL);
`

const defaults = `{"passiveEnabled":true,"semanticScanEnabled":true,"contour":{"count":4,"turns":3,"spread":2},"nucleus":{"count":8,"turns":5,"spread":2},"dormantDays":14}`

func TestConfigAndBundles(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	(&Service{DB: func() *sql.DB { return db }}).Register(reg)

	if got := string(jsonx.Marshal(routetest.Obj(t, reg, "GET", "/api/crystal/config", "", 200))); got != `{"config":`+defaults+`,"defaults":`+defaults+`,"seedSlots":3}` {
		t.Fatalf("config = %s", got)
	}
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"crystal":{"passiveEnabled":false,"contour":{"count":20,"turns":1.5},"nucleus":{"count":9},"dormantDays":99999}}')`); err != nil {
		t.Fatal(err)
	}
	c := routetest.Obj(t, reg, "GET", "/api/crystal/config", "", 200).Val("config")
	want := `{"passiveEnabled":false,"semanticScanEnabled":true,"contour":{"count":20,"turns":2,"spread":2},"nucleus":{"count":20,"turns":5,"spread":2},"dormantDays":3650}`
	if got := string(jsonx.Marshal(c)); got != want {
		t.Fatalf("config = %s", got)
	}

	for _, q := range []string{
		`INSERT INTO crystal_bundles VALUES ('b1', NULL, 't1', '["a"]', '2026-01-01')`,
		`INSERT INTO crystal_bundles VALUES ('b2', 'n', 't1', '[]', '2026-01-02')`,
		`INSERT INTO crystal_bundles VALUES ('b3', 'm', 't2', '[]', '2026-01-03')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	got := string(jsonx.Marshal(routetest.Want(t, reg, "GET", "/api/crystal/bundles?threadId=t1", "", 200)))
	if got != `[{"id":"b2","name":"n","thread_id":"t1","anchor_ids":"[]","created_at":"2026-01-02"},{"id":"b1","name":null,"thread_id":"t1","anchor_ids":"[\"a\"]","created_at":"2026-01-01"}]` {
		t.Fatalf("bundles = %s", got)
	}
	for _, q := range []string{"", "?threadId=", "?threadId=t1&threadId=t2"} {
		if l := routetest.Want(t, reg, "GET", "/api/crystal/bundles"+q, "", 200).([]any); len(l) != 3 {
			t.Fatalf("%q: %d bundles", q, len(l))
		}
	}
}
