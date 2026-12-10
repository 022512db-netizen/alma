package server

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/turnprep"
	"github.com/yetone/alma/server-go/internal/turnprompt"
)

// G220: a Telegram, Discord or WeChat message is prepared Node-less: the
// idle driver admits its source, fills the channel's effort, and answers
// its turn_prompt channel section in Go.
func TestG220IdleChannel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	for frame, want := range map[string]string{
		`{"type":"generate_response","data":{"threadId":"t","source":"telegram","ephemeralContext":"[System: x]"}}`: "",
		`{"type":"generate_response","data":{"threadId":"t","source":"discord"}}`:                                   "",
		`{"type":"generate_response","data":{"threadId":"t","source":"team"}}`:                                      "source",
	} {
		if got := idleFrameWhy([]byte(frame)); got != want {
			t.Errorf("%s: %q, want %q", frame, got, want)
		}
	}

	db := g23DB(t)
	if _, err := db.Exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO app_settings VALUES ('default', '{"telegram":{"reasoningEffort":"xhigh"},"discord":{"reasoningEffort":""}}')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	s.Settings = &settings.Service{DB: func() *sql.DB { return db }}
	ctx := context.Background()
	send := func(src string, effort any) turnprep.EnteredSend {
		return turnprep.EnteredSend{Model: "p:m", Effort: effort, Facts: nodebridge.TurnEnteredFacts{Source: src, HasSource: true}}
	}
	for _, c := range []struct {
		e    turnprep.EnteredSend
		set  bool
		want any
	}{
		{send("telegram-group", nil), true, "xhigh"},
		{send("telegram", "low"), false, "low"}, // the send's own wins
		{send("discord", nil), false, nil},      // empty keeps the thread's
		{send("cron", nil), false, nil},
	} {
		e := c.e
		set, why := s.idleChannelEffort(ctx, &e)
		if why != "" || set != c.set || e.Effort != c.want {
			t.Errorf("%s: set %v effort %v why %q", c.e.Source(), set, e.Effort, why)
		}
	}
	if _, err := db.Exec(`UPDATE app_settings SET settings_data = '[1]'`); err != nil {
		t.Fatal(err)
	}
	e := send("telegram", nil)
	if _, why := s.idleChannelEffort(ctx, &e); !strings.HasPrefix(why, "settings: ") {
		t.Errorf("unreadable settings: %q", why)
	}

	// The channel section turnprep builds is answered in process.
	b := turnprep.PromptBodies(send("weixin", nil), turnprep.BodyInputs{ThreadID: "t", Workspace: &turnprep.WorkspaceInputs{}})
	if b["channel"].Why != "" || b["channel"].Absent {
		t.Fatalf("channel body: %+v", b["channel"])
	}
	ans := s.turnPromptSection(ctx, "channel", b["channel"].Value)
	p, _ := turnprompt.Channel("weixin")
	if r, ok := jsonx.AsObject(ans.Val("result")); !ok || r.Val("system") != p.System || p.System == "" {
		t.Fatalf("channel answer: %s", jsonx.Marshal(ans))
	}
}
