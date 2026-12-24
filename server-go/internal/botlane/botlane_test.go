package botlane

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestLanesInTheDatabase(t *testing.T) {
	ctx := context.Background()
	db := routetest.DB(t, `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT);
INSERT INTO chat_threads VALUES
 ('null', NULL), ('empty', ''), ('plain', '{}'), ('broken', '{"botLane":{'), ('array', '["botLane"]'),
 ('jsnull', '{"botLane":null}'), ('nested', '{"note":{"botLane":{"botId":"x"}}}'), ('quoted', '{"note":"\"botLane\""}'),
 ('team', '{"teamChannel":true}'), ('room', '{"botRoom":{"botIds":["alma"]}}'),
 ('lane', '{"teamChannel":true,"botLane":{"botId":"alma","roomThreadId":"room"}}'),
 ('bare', '{"botLane":{"botId":"alma","roomThreadId":"room"}}');`)
	ids := func(q string) string {
		t.Helper()
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			out = append(out, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(out, ",")
	}
	const shown = "array,broken,empty,jsnull,nested,null,plain,quoted,room,team"
	if got := ids(`SELECT id FROM chat_threads WHERE ` + NotLane("") + ` ORDER BY id`); got != shown {
		t.Errorf("not lanes: %s", got)
	}
	if got := ids(`SELECT t.id FROM chat_threads t WHERE ` + NotLane("t.") + ` ORDER BY t.id`); got != shown {
		t.Errorf("not lanes, aliased: %s", got)
	}
	if got := ids(`SELECT id FROM (` + IDs + `) ORDER BY id`); got != "bare,lane" {
		t.Errorf("lanes: %s", got)
	}

	var s Set
	if s.Has("lane") || s.Has("") {
		t.Error("an empty set has a lane")
	}
	s.Add("")
	s.Add("new")
	if err := s.Load(ctx, db); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"lane": true, "bare": true, "new": true, "team": false, "room": false, "": false} {
		if s.Has(id) != want {
			t.Errorf("Has(%q) = %v", id, !want)
		}
	}
	if err := s.Load(ctx, routetest.DB(t, `CREATE TABLE x (id TEXT)`)); err == nil {
		t.Error("a database without threads loaded")
	}
}
