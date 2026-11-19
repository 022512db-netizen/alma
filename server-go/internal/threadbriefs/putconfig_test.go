package threadbriefs

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/settings"
)

func TestPutConfig(t *testing.T) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	var order []string
	(&Service{
		DB:       func() *sql.DB { return db },
		Settings: &settings.Service{DB: func() *sql.DB { return db }},
		ThreadSync: func(_ context.Context, typ string, data any) error {
			order = append(order, typ+" "+string(jsonx.Marshal(data)))
			return nil
		},
		Node: func(_ context.Context, b *jsonx.Object) (*jsonx.Object, error) {
			order = append(order, "node "+string(jsonx.Marshal(b)))
			return jsonx.NewObject(), nil
		},
	}).Register(reg)

	got := string(jsonx.Marshal(routetest.Obj(t, reg, "PUT", "/api/thread-briefs/config", `{"enabled":false,"minUserTurns":9}`, 200)))
	off := `{"enabled":false,"autoTodo":true,"projectSuggestions":true,"minUserTurns":9,"minNewChars":400,"cluster":{"threads":3,"spread":2}}`
	if got != `{"config":`+off+`}` {
		t.Fatalf("got %s", got)
	}
	if len(order) != 1 || order[0] != "thread_brief_config_changed "+off {
		t.Fatalf("order = %v", order)
	}
	var stored string
	db.QueryRow(`SELECT settings_data FROM app_settings WHERE id = 'default'`).Scan(&stored)
	if c := routetest.Obj(t, reg, "GET", "/api/thread-briefs/config", "", 200); string(jsonx.Marshal(c.Val("config"))) != off {
		t.Fatalf("stored %s", stored)
	}

	// Enabled: ensureEnabledAt stamps thread_brief_meta here, before the
	// broadcast, and keeps the first stamp.
	stamp := func() string {
		var v string
		db.QueryRow(`SELECT value FROM thread_brief_meta WHERE key = 'enabledAt'`).Scan(&v)
		return v
	}
	order = nil
	routetest.Obj(t, reg, "PUT", "/api/thread-briefs/config", "", 200)
	first := stamp()
	if len(order) != 1 || order[0] != "thread_brief_config_changed "+defaults || len(first) != 24 {
		t.Fatalf("order = %v, enabledAt %q", order, first)
	}
	routetest.Obj(t, reg, "PUT", "/api/thread-briefs/config", "", 200)
	if got := stamp(); got != first {
		t.Fatalf("enabledAt moved: %q → %q", first, got)
	}
	// The kill switch leaves the stamp to Node (threads-rt brief-enabled).
	t.Setenv(EnabledAtEnv, "1")
	order = nil
	routetest.Obj(t, reg, "PUT", "/api/thread-briefs/config", "", 200)
	if len(order) != 2 || order[0] != `node {"op":"brief-enabled"}` || order[1] != "thread_brief_config_changed "+defaults {
		t.Fatalf("kill switch: order = %v", order)
	}
	for _, body := range []string{`{"minUserTurns":"3"}`, `[1]`, `{"x":"\ud800"}`} {
		if _, err := routetest.Do(t, reg, "PUT", "/api/thread-briefs/config", body); err != httpx.ErrDefer {
			t.Fatalf("%s: %v", body, err)
		}
	}
	_, reg2 := setup(t)
	if _, err := routetest.Do(t, reg2, "PUT", "/api/thread-briefs/config", `{}`); err != httpx.ErrDefer {
		t.Fatalf("no settings writer: %v", err)
	}
}
