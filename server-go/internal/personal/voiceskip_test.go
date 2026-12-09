package personal

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
)

// G177: Node is asked to read a reply out only where it might.
func TestG177VoiceReplySkip(t *testing.T) {
	for _, k := range []string{"ALMA_NODE_GEN_PERSONAL_HOST", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Setenv(k, "")
	}
	db, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, message TEXT, metadata TEXT)`)
	exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`)
	exec(`INSERT INTO chat_messages VALUES
		('u1', 't', '{"role":"user","parts":[{"type":"text","text":"hi"}]}', NULL),
		('a1', 't', '{"role":"assistant","parts":[{"type":"text","text":"hello"}]}', '{}'),
		('a2', 't', '{"role":"assistant","parts":[{"type":"text","text":"  "},{"type":"tool-x"}]}', NULL),
		('a3', 't', '{"role":"assistant","parts":[{"type":"text","text":"again"}]}', '{"personalDuplicateOf":"a1"}'),
		('a4', 't', '{"role":"assistant","parts":[null]}', NULL),
		('v1', 'tv', '{"role":"user","parts":[]}', '{"voice":{"url":"x"}}'),
		('av', 'tv', '{"role":"assistant","parts":[{"type":"text","text":"heard you"}]}', NULL)`)
	var asked int
	h := &NodeHost{
		DB: func() *sql.DB { return db },
		Call: func(_ context.Context, body any, _ bool) (any, error) {
			if body.(*jsonx.Object).Val("op") == "voiceReply" {
				asked++
			}
			return nil, nil
		},
	}
	ctx := context.Background()
	check := func(settings, thread, id string, node bool) {
		t.Helper()
		exec(`DELETE FROM app_settings`)
		if settings != "" {
			exec(`INSERT INTO app_settings VALUES ('default', ?)`, settings)
		}
		asked = 0
		h.VoiceReply(ctx, thread, id)
		if (asked == 1) != node {
			t.Errorf("%s %s/%s: asked Node %d", settings, thread, id, asked)
		}
	}
	// Unset and inbound: only an answer to a voice message.
	check("", "t", "a1", false)
	check(`{"tts":{"auto":"inbound"}}`, "t", "a1", false)
	check("", "tv", "av", true)
	// off never, always and smart ask Node.
	check(`{"tts":{"auto":"off"}}`, "tv", "av", false)
	check(`{"tts":{"auto":"always"}}`, "t", "a1", true)
	check(`{"tts":{"auto":"smart"}}`, "t", "a1", true)
	check(`{"tts":{"auto":5}}`, "t", "a1", true)
	check(`[]`, "t", "a1", false) // parseStoredSettings throws
	// Not a reply with words to read.
	for _, c := range [][2]string{{"t", "u1"}, {"t", "a2"}, {"t", "a3"}, {"t", "gone"}, {"other", "a1"}} {
		check(`{"tts":{"auto":"always"}}`, c[0], c[1], false)
	}
	check(`{"tts":{"auto":"always"}}`, "t", "a4", true) // a null part: Node's
	// G11 reads off: every one is Node's.
	t.Setenv("ALMA_NODE_GEN_PERSONAL_HOST", "1")
	check(`{"tts":{"auto":"off"}}`, "t", "a1", true)
}
