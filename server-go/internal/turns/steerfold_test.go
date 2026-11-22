package turns

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestSteerFoldReads(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, metadata TEXT);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, message TEXT);`)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO chat_threads VALUES ('t1', '{"activePath":["a","b"]}'), ('t2', NULL), ('t3', '{"activePath":"x"}'), ('t4', '{"activePath":[1]}')`)
	exec(`INSERT INTO chat_messages VALUES
	('m1', '{"parts":[{"type":"text","state":"done"},{"type":"tool-x","state":"streaming"}]}'),
	('m2', '{"parts":[{"type":"reasoning","state":"streaming"}]}'),
	('m3', '{"parts":[{"type":"text","state":"streaming"}]}')`)

	for id, want := range map[string]bool{"m1": false, "m2": true, "m3": true, "none": false} {
		got, err := bubbleNeedsSettle(ctx, db, id)
		if err != nil || got != want {
			t.Errorf("bubbleNeedsSettle(%s) = %v, %v; want %v", id, got, err, want)
		}
	}
	if p, err := threadActivePath(ctx, db, "t1"); err != nil || len(p) != 2 || p[1] != "b" {
		t.Errorf("t1 path %v %v", p, err)
	}
	for _, id := range []string{"t2", "t3", "missing"} {
		if p, err := threadActivePath(ctx, db, id); err != nil || len(p) != 0 {
			t.Errorf("%s path %v %v", id, p, err)
		}
	}
	if _, err := threadActivePath(ctx, db, "t4"); err == nil {
		t.Error("t4: a non-string entry is not Go's")
	}

	for _, c := range []struct {
		body string
		want bool
	}{
		{`{"role":"user","parts":[{"type":"text","text":"hi"}]}`, false},
		{`{"role":"user","parts":[{"type":"text"},{"type":"file","url":"x"}]}`, true},
		{`not json`, true},
	} {
		if got := steerHasFilePart(json.RawMessage(c.body)); got != c.want {
			t.Errorf("steerHasFilePart(%s) = %v", c.body, got)
		}
	}
}

func TestSteeringInGoSwitch(t *testing.T) {
	for _, k := range []string{"ALMA_NODE_GEN_STEERING", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(k, func(t *testing.T) {
			if !SteeringInGoEnabled() {
				t.Skip("switch set in the environment")
			}
			t.Setenv(k, "1")
			if SteeringInGoEnabled() {
				t.Errorf("%s=1 leaves steering in Go", k)
			}
		})
	}
}
