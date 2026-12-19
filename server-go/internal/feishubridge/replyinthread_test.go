package feishubridge

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

// replyInThread (Discord: closedai777): the reply opens a topic on the
// user's plain group message, sent in its thread, and the topic it opened
// is bound to the turn's thread, so the user's next message in that topic
// continues the conversation. A reply in an existing topic binds nothing.
func TestReplyOpensTopic(t *testing.T) {
	if got := newTopicMappingUserID("om_u"); got != "group:msg:om_u" {
		t.Fatalf("new topic key %q", got)
	}
	db := routetest.DB(t, `CREATE TABLE channel_mappings (id TEXT PRIMARY KEY, platform TEXT NOT NULL, external_chat_id TEXT NOT NULL,
 external_user_id TEXT NOT NULL, thread_id TEXT NOT NULL, is_active INTEGER DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, attached INTEGER NOT NULL DEFAULT 0);`)
	f := &fakeRT{topic: "omt_7"}
	b := newTestBot(t, f)
	b.s.cfg.DB = func() *sql.DB { return db }

	bound := func() []string {
		rows, err := db.Query(`SELECT external_user_id || ' ' || thread_id || ' ' || is_active FROM channel_mappings WHERE external_chat_id = 'oc_1' ORDER BY external_user_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}

	g := &gen{channelID: "oc_1", threadID: "t1", userMessageID: "om_u", isGroupChat: true, inTopic: true, opensTopic: true, accumulatedText: "Hi."}
	b.gens["t1"] = g
	if attempted, err := b.deliver(g, "t1"); err != nil || !attempted {
		t.Fatalf("deliver: %v %v", attempted, err)
	}
	if got := strings.Join(f.take(), "\n"); !strings.HasPrefix(got, `sendMessageWithOutcome ["oc_1","Hi.","om_u",true]`) {
		t.Fatalf("calls:\n%s", got)
	}
	if got := strings.Join(bound(), ","); got != "group:topic:omt_7 t1 1" {
		t.Fatalf("bound %q", got)
	}

	// Already in a topic: nothing new to bind.
	f.topic = "omt_8"
	g2 := &gen{channelID: "oc_1", threadID: "t2", userMessageID: "om_v", isGroupChat: true, inTopic: true, accumulatedText: "Again."}
	b.gens["t2"] = g2
	if _, err := b.deliver(g2, "t2"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(bound(), ","); got != "group:topic:omt_7 t1 1" {
		t.Fatalf("bound after a topic reply %q", got)
	}
}
