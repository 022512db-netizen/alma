package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mobilepush"
)

// G137: with herdr on Go, an agent that needs you and the Live Activity go
// out through Go's push sender, as firePhoneAgentNotification and
// mobilePush.updateActivity sent them.
func TestG137HerdrPush(t *testing.T) {
	s, _, _ := pushServer(t)
	var frames []string
	s.Push = &mobilepush.Sender{DB: s.DB, Send: func(f *jsonx.Object) bool {
		frames = append(frames, f.String())
		return true
	}}
	alert := herdr.AgentAlert{PaneID: "w1:p1", Title: "claude · app", Body: "Allow Bash?", Actions: "blocked", Screen: "$ rm -rf build"}

	// Someone is at the Mac: the phone stays quiet.
	s.herdrAgentPush(alert)
	if len(frames) != 0 {
		t.Fatal(frames)
	}
	t.Setenv("ALMA_MOBILE_PUSH_IGNORE_IDLE", "1")
	s.herdrAgentPush(alert)
	s.herdrAgentPush(herdr.AgentAlert{PaneID: "w1:p2", Title: "codex", Body: "Done"})
	if len(frames) != 2 {
		t.Fatal(frames)
	}
	for _, want := range []string{
		`"thread-id":"herdr:w1:p1","category":"herdr.blocked"}`,
		`"alma":{"kind":"agent","threadId":"herdr:w1:p1","paneId":"w1:p1","screen":"$ rm -rf build"}`,
		`"collapseId":"agent:herdr:w1:p1"`,
	} {
		if !strings.Contains(frames[0], want) {
			t.Errorf("%s\nlacks %s", frames[0], want)
		}
	}
	if strings.Contains(frames[1], "category") || strings.Contains(frames[1], "screen") || !strings.Contains(frames[1], `"paneId":"w1:p2"}`) {
		t.Error(frames[1])
	}

	// The Live Activity: to its own token, as it is, marked liveactivity.
	push, _ := jsonx.Parse([]byte(`{"token":"abc","environment":"sandbox","payload":{"aps":{"event":"update"}},"priority":10}`))
	s.herdrActivityPush(push.(*jsonx.Object))
	if len(frames) != 3 || !strings.HasPrefix(frames[2], `{"t":"push","id":"p3-`) ||
		!strings.HasSuffix(frames[2], `"notifications":[{"token":"abc","environment":"sandbox","payload":{"aps":{"event":"update"}},"priority":10,"pushType":"liveactivity"}]}`) {
		t.Fatal(frames)
	}
	if strings.Contains(push.(*jsonx.Object).String(), "pushType") {
		t.Fatal("the push itself was changed")
	}

	// Alma-only mode (general.herdrEnabled = false) suppresses Herdr phone pushes and Live Activity (Discord: royce).
	if _, err := s.DB().Exec(`CREATE TABLE IF NOT EXISTS app_settings (id TEXT PRIMARY KEY, settings_data TEXT, created_at TEXT, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', '{"general":{"herdrEnabled":false}}', '2026-12-17T00:00:00Z', '2026-12-17T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	before := len(frames)
	s.herdrAgentPush(alert)
	s.herdrActivityPush(push.(*jsonx.Object))
	if len(frames) != before {
		t.Fatalf("expected 0 pushes in Alma-only mode, got %d new", len(frames)-before)
	}

	// No sender (Node's push): nothing, and no panic.
	s.Push = nil
	s.herdrAgentPush(alert)
	s.herdrActivityPush(push.(*jsonx.Object))

}

func TestG137HerdrPushNodeSource(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "server.ts"))
	if err != nil {
		t.Skip(err)
	}
	push, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "mobile-push.ts"))
	if err != nil {
		t.Skip(err)
	}
	for _, line := range []string{
		"threadId: `herdr:${paneId}`,",
		"category: actions ? `herdr.${actions}` : undefined,",
		"data: { paneId, ...(screen ? { screen } : {}) },",
		"onLiveActivity: push => mobilePush?.updateActivity(push),",
	} {
		if !strings.Contains(string(src), line) {
			t.Errorf("server.ts no longer has %q", line)
		}
	}
	if !strings.Contains(string(push), "notifications: [{ ...update, pushType: 'liveactivity' }],") {
		t.Error("mobile-push.ts updateActivity changed")
	}
}
