package providers

import (
	"context"
	"database/sql"
	"testing"
)

// Settings → Network's proxy as the HTTP(S)_PROXY a stdio MCP server is
// given (Discord: xinmm).
func TestChildProxyURL(t *testing.T) {
	r := newRig(t)
	db := func() *sql.DB { return r.db }
	resolve := func(_ context.Context, target string) (string, error) {
		if target != "https://registry.npmjs.org/" {
			t.Fatalf("resolved %q", target)
		}
		return "http://sys:3128", nil
	}
	for _, c := range []struct{ network, want string }{
		{`{"proxy":{"enabled":false,"type":"http","host":"h","port":7890}}`, ""},
		{`{"proxy":{"enabled":true,"type":"http","host":"","port":7890}}`, ""},
		{`{"proxy":{"enabled":true,"type":"http","host":"127.0.0.1","port":7890}}`, "http://127.0.0.1:7890"},
		{`{"proxy":{"enabled":true,"type":"socks5","host":"h","port":"1080","username":"u","password":"p@ss"}}`, "socks5://u:p%40ss@h:1080"},
		{`{"proxy":{"enabled":true,"type":"http","host":"::1","port":8080}}`, "http://[::1]:8080"},
		{`{"proxy":{"enabled":true,"type":"system"}}`, "http://sys:3128"},
	} {
		if _, err := r.db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data) VALUES ('default', ?)`, `{"network":`+c.network+`}`); err != nil {
			t.Fatal(err)
		}
		if got := ChildProxyURL(context.Background(), db, resolve, "https://registry.npmjs.org/"); got != c.want {
			t.Errorf("%s: %q, want %q", c.network, got, c.want)
		}
	}
	if got := ChildProxyURL(context.Background(), db, nil, "x"); got != "" {
		t.Errorf("system without a resolver: %q", got)
	}
}
