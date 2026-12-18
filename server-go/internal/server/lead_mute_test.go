package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/lead"
	"github.com/yetone/alma/server-go/internal/mobilepush"
	"github.com/yetone/alma/server-go/internal/settings"
)

// leadMuteLeads: lead1 leads kid2 (Alma) and the herdr pane p-mid, which
// leads p-grand in turn; kid1 is a child only by its metadata.leadParentId.
const leadMuteLeads = `{"version":2,"leads":{
 "alma:lead1":{"ref":"alma:lead1","active":true,"children":[{"ref":"alma:kid2"},{"ref":"herdr:p-mid"},{"ref":"alma:lead1"}]},
 "herdr:p-mid":{"ref":"herdr:p-mid","active":true,"children":[{"ref":"herdr:p-grand","archived":true}]}
}}`

func TestLeadChildNotificationMute(t *testing.T) {
	schema := g37bSchema + `
CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL, updated_at TEXT);
ALTER TABLE chat_threads ADD COLUMN metadata TEXT;
`
	s, db, sent := pushServerWith(t, schema)
	s.Settings = &settings.Service{DB: s.DB}
	s.Push.Mute = s.leadChildPushMuted
	file := filepath.Join(t.TempDir(), "leads.json")
	if err := os.WriteFile(file, []byte(leadMuteLeads), 0o644); err != nil {
		t.Fatal(err)
	}
	s.leads = lead.New(lead.Options{File: file})
	ctx := context.Background()
	t.Setenv("ALMA_MOBILE_PUSH_IGNORE_IDLE", "1")
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO chat_threads (id, title, metadata) VALUES
		('lead1', 'Main Lead', '{}'),
		('kid1', 'Subtask 1', '{"leadParentId":"lead1"}'),
		('kid2', 'Subtask 2', '{}'),
		('solo', 'Solo', '{}')`)
	exec(`INSERT INTO chat_messages (id, message) VALUES
		('ml', '{"parts":[{"type":"text","text":"All subtasks summarized"}]}'),
		('mk', '{"parts":[{"type":"text","text":"Subtask finished"}]}')`)
	setUI := func(ui string) {
		t.Helper()
		exec(`INSERT OR REPLACE INTO app_settings (id, settings_data, updated_at) VALUES ('default', ?, '2026-01-01T00:00:00.000Z')`, `{"ui":`+ui+`}`)
	}
	agent := func(pane, actions string) {
		t.Helper()
		c := mobilepush.Content{ThreadID: "herdr:" + pane, Title: pane, Body: "body", Kind: "agent"}
		if actions != "" {
			c.Category = "herdr." + actions
		}
		if _, err := s.Push.Notify(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	reply := func(thread, msg string) {
		t.Helper()
		if err := s.replyNotifyGo(ctx, db, thread, msg, ""); err != nil {
			t.Fatal(err)
		}
	}
	question := func(thread string) {
		t.Helper()
		if err := s.phoneQuestion(ctx, thread, "req-"+thread, "Allow Bash Command?", "rm -rf build"); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(step string, want ...string) {
		t.Helper()
		if len(*sent) != len(want) {
			t.Fatalf("%s: sent %q, want %q", step, *sent, want)
		}
		for i := range want {
			if (*sent)[i] != want[i] {
				t.Fatalf("%s: sent %q, want %q", step, *sent, want)
			}
		}
		*sent = nil
	}

	// Unset: children's finished rounds are muted, the lead is not.
	reply("lead1", "ml")
	expect("lead", "reply|Main Lead|All subtasks summarized")
	reply("solo", "mk")
	expect("not a child", "reply|Solo|Subtask finished")
	reply("kid1", "mk") // metadata.leadParentId
	reply("kid2", "mk") // leads.json
	agent("p-mid", "done")
	agent("p-grand", "done") // a grandchild, archived
	expect("children finished")
	// A child that needs the user still notifies.
	question("kid2")
	agent("p-grand", "blocked")
	agent("p-mid", "") // stopped on the user with no prompt
	expect("children need you",
		"question|Subtask 2|Allow Bash Command? — rm -rf build|req-kid2",
		"agent|p-grand|body",
		"agent|p-mid|body")

	// Needs-you off: those are muted too; the lead's still go out.
	setUI(`{"notifyLeadChildNeedsYou":false}`)
	question("kid2")
	agent("p-grand", "blocked")
	expect("needs you muted")
	question("lead1")
	expect("lead question", "question|Main Lead|Allow Bash Command? — rm -rf build|req-lead1")

	// Off: every child notifies again.
	setUI(`{"muteLeadChildNotifications":false,"notifyLeadChildNeedsYou":false}`)
	reply("kid1", "mk")
	agent("p-grand", "done")
	expect("mute off", "reply|Subtask 1|Subtask finished", "agent|p-grand|body")
}

func TestLeadMutePrefsOf(t *testing.T) {
	p := leadMutePrefsOf(nil)
	if !p.Mute || !p.NeedsYou {
		t.Fatalf("defaults %+v", p)
	}
	for _, c := range []struct {
		p               leadMutePrefs
		child, needsYou bool
		want            bool
	}{
		{leadMutePrefs{true, true}, false, false, false},
		{leadMutePrefs{true, true}, true, false, true},
		{leadMutePrefs{true, true}, true, true, false},
		{leadMutePrefs{true, false}, true, true, true},
		{leadMutePrefs{false, false}, true, false, false},
	} {
		if got := c.p.muted(c.child, c.needsYou); got != c.want {
			t.Errorf("%+v.muted(%v, %v) = %v", c.p, c.child, c.needsYou, got)
		}
	}
}

func TestLeadIsChildInFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "leads.json")
	if err := os.WriteFile(file, []byte(leadMuteLeads), 0o644); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]bool{
		"alma:lead1": false, "alma://thread/kid2": true, "herdr:p-mid": true, "herdr:p-grand": true,
		"herdr:0123456789abcdef/p-grand": false, "alma:solo": false, "nonsense": false,
	} {
		if got := lead.IsChildInFile(file, ref); got != want {
			t.Errorf("IsChildInFile(%q) = %v, want %v", ref, got, want)
		}
	}
}
