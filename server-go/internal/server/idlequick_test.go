package server

import (
	"context"
	"database/sql"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/settings"
)

// TestG27IdleQuickChat: prepareTurn's QuickChat injection for the idle
// driver: off by the setting, the pre-warmed context rendered, no context
// left to Node's probe on macOS only.
func TestG27IdleQuickChat(t *testing.T) {
	db := g23DB(t)
	if _, err := db.Exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	ctx := context.Background()
	const pre = `,"hummingbirdContext":{"frontApp":{"appName":"Notes","windowTitle":"W <1>"},"traversal":{"content":"a & b","source":"ax"}}`
	frame := func(rest string) []byte {
		return []byte(`{"type":"generate_response","data":{"threadId":"t"` + rest + `}}`)
	}
	probe := ""
	if runtime.GOOS == "darwin" {
		probe = "QuickChat with no pre-warmed context (the focused-window probe is Node's)"
	}
	for _, c := range []struct {
		settings, rest string
		quick          bool
		snippet, why   string
	}{
		{"", "", false, "", ""},
		{"", `,"fromQuickChat":false` + pre, false, "", ""},
		{"", `,"fromQuickChat":true` + pre, true, "<front-app name=\"Notes\" window=\"W &lt;1&gt;\"/>\n<context>\na &amp; b\n</context>", ""},
		{`{"general":{"quickChatInjectScreenContext":false}}`, `,"fromQuickChat":true` + pre, true, "", ""},
		{`{"general":{"quickChatInjectScreenContext":true}}`, `,"fromQuickChat":true`, true, "", probe},
		{"", `,"fromQuickChat":true,"hummingbirdContext":{"frontApp":null,"traversal":null}`, true, "", probe},
	} {
		if _, err := db.Exec(`DELETE FROM app_settings`); err != nil {
			t.Fatal(err)
		}
		if c.settings != "" {
			if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', ?)`, c.settings); err != nil {
				t.Fatal(err)
			}
		}
		quick, snippet, why := s.idleQuickChat(ctx, frame(c.rest))
		if quick != c.quick || snippet != c.snippet || why != c.why {
			t.Errorf("%s %s: %v %q %q", c.settings, c.rest, quick, snippet, why)
		}
	}
}
