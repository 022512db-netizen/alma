package server

import (
	"context"
	"database/sql"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// G224: a Feishu or Lark message on the idle driver: admitted, the
// channel's effort from its own settings section, and no channel prompt
// section (turn-channel.ts CHANNEL_SOURCES leaves them out).
func TestG224IdleFeishu(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	for frame, want := range map[string]string{
		`{"type":"generate_response","data":{"threadId":"t","source":"feishu","ephemeralContext":"[quoted]"}}`: "",
		`{"type":"generate_response","data":{"threadId":"t","source":"lark"}}`:                                 "",
		`{"type":"generate_response","data":{"threadId":"t","source":"raft"}}`:                                 "", // G284
		`{"type":"generate_response","data":{"threadId":"t","source":"carrier-pigeon"}}`:                       "source",
	} {
		if got := idleFrameWhy([]byte(frame)); got != want {
			t.Errorf("%s: %q, want %q", frame, got, want)
		}
	}

	db := g23DB(t)
	if _, err := db.Exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"feishu":{"reasoningEffort":"high"},"lark":{"reasoningEffort":"low"}}')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	send := func(src string) turnprep.EnteredSend {
		return turnprep.EnteredSend{Model: "p:m", Facts: nodebridge.TurnEnteredFacts{Source: src, HasSource: true}}
	}
	for src, want := range map[string]string{"feishu": "high", "lark": "low"} {
		e := send(src)
		if set, why := s.idleChannelEffort(context.Background(), &e); why != "" || !set || e.Effort != want {
			t.Errorf("%s: set %v effort %v why %q", src, set, e.Effort, why)
		}
	}
	b := turnprep.PromptBodies(send("feishu"), turnprep.BodyInputs{ThreadID: "t", Workspace: &turnprep.WorkspaceInputs{}})
	if c := b["channel"]; c.Why != "" || !c.Absent {
		t.Fatalf("channel body: %+v", c)
	}

	t.Setenv("ALMA_NODE_IDLE_FEISHU", "1")
	if got := idleFrameWhy([]byte(`{"type":"generate_response","data":{"threadId":"t","source":"feishu"}}`)); got != "source" {
		t.Errorf("kill switch: %q", got)
	}
}
