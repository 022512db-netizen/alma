package threadshttp

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// A room member's lane is found by none of the thread lists and searches,
// told by botLane itself: the teamChannel flag beside it may be missing.
func TestRoomLanesAreNeverListedOrFound(t *testing.T) {
	db, reg, _ := setup(t)
	const lane = `{"botLane":{"botId":"alma","roomThreadId":"room"}}`
	thread(t, db, "room", "needle room", `{"botRoom":{"botIds":["alma"]}}`)
	thread(t, db, "lane", "Room lane · needle", `{"teamChannel":true,"botLane":{"botId":"alma","roomThreadId":"room"}}`)
	thread(t, db, "lane2", "Room lane · needle 2", lane)
	thread(t, db, "null", "needle null", `{"botLane":null,"teamChannel":false}`)
	thread(t, db, "quote", `needle about "botLane"`, `{"note":"\"botLane\""}`)
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS fts_metadata (key TEXT PRIMARY KEY, value TEXT)`,
		`CREATE VIRTUAL TABLE messages_fts USING fts5(message_id UNINDEXED, thread_id UNINDEXED, content)`,
	} {
		exec(t, db, ddl)
	}
	for _, id := range []string{"room", "lane", "lane2"} {
		message(t, db, "m-"+id, id, "", ts, ts)
		exec(t, db, `UPDATE chat_messages SET message = '{"id":"ui","role":"user","parts":[{"type":"text","text":"a haystack"}]}' WHERE id = ?`, "m-"+id)
		exec(t, db, `INSERT INTO messages_fts (message_id, thread_id, content) VALUES (?, ?, 'a haystack')`, "m-"+id, id)
	}
	ids := func(target string) string {
		t.Helper()
		var out []string
		for _, x := range routetest.Want(t, reg, "GET", target, "", 200).([]any) {
			id := x.(*jsonx.Object).Val("id").(string)
			if strings.HasPrefix(id, "lane") {
				t.Errorf("%s returned the lane %s", target, id)
			}
			out = append(out, id)
		}
		return strings.Join(out, ",")
	}
	for _, q := range []string{"", "?fields=list", "?showExternal=true", "?includeCron=true"} {
		if got := strings.Count(ids("/api/threads"+q), ",") + 1; got != 3 {
			t.Errorf("/api/threads%s: %d threads, want 3", q, got)
		}
	}
	if got := ids("/api/threads?ids=room,lane,lane2"); got != "room" {
		t.Errorf("ids: %s", got)
	}
	if got := strings.Count(ids("/api/search/threads?q=needle&metadataOnly=1"), ",") + 1; got != 3 {
		t.Errorf("title search: %d threads, want 3", got)
	}
	if got := ids("/api/search/threads?q=haystack"); got != "room" {
		t.Errorf("message search by thread: %s", got)
	}
	res, err := SearchMessages(context.Background(), db, "haystack", MessageSearchOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 1 || res.Results[0].ThreadID != "room" {
		t.Errorf("message search: %+v", res.Results)
	}

	// The contentless index reads the thread off its map.
	exec(t, db, `DROP TABLE messages_fts`)
	exec(t, db, `CREATE VIRTUAL TABLE messages_fts USING fts5(content, content='')`)
	exec(t, db, `CREATE TABLE messages_fts_map (fts_rowid INTEGER PRIMARY KEY, message_id TEXT, thread_id TEXT)`)
	exec(t, db, `INSERT INTO fts_metadata (key, value) VALUES ('messages_fts_contentless', '1')`)
	for i, id := range []string{"room", "lane", "lane2"} {
		exec(t, db, `INSERT INTO messages_fts (rowid, content) VALUES (?, 'a haystack')`, i+1)
		exec(t, db, `INSERT INTO messages_fts_map VALUES (?, ?, ?)`, i+1, "m-"+id, id)
	}
	if got := ids("/api/search/threads?q=haystack"); got != "room" {
		t.Errorf("contentless search: %s", got)
	}

	if p := autoArchivePatch(aaCandidate{id: "lane2", metadata: lane, updatedAt: ts}, "2027-01-01T00:00:00.000Z", ts, nil); p != nil {
		t.Errorf("a lane was archived: %s", jsonx.Marshal(p))
	}
}
