package threadshttp

import (
	"context"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// batchDeleteIDs: string ids in order, then title matches with the LIKE
// wildcards escaped, deduplicated; a falsy skipGenerating or no ids defers
// to Node.
func TestB31BatchDeleteIDs(t *testing.T) {
	db := routetest.DB(t, schema)
	for _, r := range [][2]string{{"t1", `50%_off\ sale`}, {"t2", `50XYoff\ sale`}, {"t3", "other"}} {
		exec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at) VALUES (?, ?, '2026-01-01', '2026-01-01')`, r[0], r[1])
	}
	// A bot room member's hidden thread the title would match too.
	exec(t, db, `INSERT INTO chat_threads (id, title, created_at, updated_at, metadata) VALUES ('lane', '50%_off\ lane', '2026-01-01', '2026-01-01', '{"teamChannel":true,"botLane":{"botId":"alma","roomThreadId":"r1"}}')`)
	body := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	ctx := context.Background()
	for _, c := range []struct{ in, want string }{
		{`{"threadIds":["t3",42,"x","t3"],"titlePattern":"  50%_off\\ "}`, "t3,x,t1"},
		{`{"threadIds":["t1"],"titlePattern":"   "}`, "t1"},
		{`{"threadIds":["t1"],"skipGenerating":true}`, "t1"},
		{`{"threadIds":["t1"],"skipGenerating":0}`, "defer"},
		{`{"threadIds":[42]}`, "defer"},
		{`{}`, "defer"},
	} {
		ids, ok := batchDeleteIDs(ctx, db, body(c.in))
		got := strings.Join(ids, ",")
		if !ok {
			got = "defer"
		}
		if got != c.want {
			t.Errorf("%s: got %s, want %s", c.in, got, c.want)
		}
	}
}

// goalWrite is setGoalCore's branch and value; cutUnits is slice(0, n) in
// UTF-16 units.
func TestB31GoalWrite(t *testing.T) {
	parse := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	active := `{"goal":{"condition":"c","setAt":1,"turnsEvaluated":3,"pausedAt":2,"x":1}}`
	for _, c := range []struct{ meta, body, kind, want string }{
		{`{}`, `{"condition":"  new  "}`, "create", `{"condition":"new","setAt":7,"turnsEvaluated":0}`},
		{active, `{"condition":"z","paused":true}`, "pause", `{"condition":"c","setAt":1,"turnsEvaluated":3,"pausedAt":7,"x":1}`},
		{active, `{"condition":"z","paused":null}`, "pause", `{"condition":"c","setAt":1,"turnsEvaluated":3,"x":1}`},
		{active, `{"condition":"z","edit":1}`, "edit", `{"condition":"z","setAt":1,"turnsEvaluated":3,"pausedAt":2,"x":1}`},
		{active, `{"condition":"z","edit":0}`, "create", `{"condition":"z","setAt":7,"turnsEvaluated":0}`},
		{`{"goal":{"condition":"c","achievedAt":5}}`, `{"condition":"z","paused":true}`, "create", `{"condition":"z","setAt":7,"turnsEvaluated":0}`},
		{`{"goal":{"condition":1}}`, `{"condition":"z","edit":true}`, "create", `{"condition":"z","setAt":7,"turnsEvaluated":0}`},
		{`{"goal":null}`, `{"condition":"z"}`, "create", `{"condition":"z","setAt":7,"turnsEvaluated":0}`},
		{`{"goal":"x"}`, `{"condition":"z"}`, "defer", ""},
		{`{"goal":[]}`, `{"condition":"z"}`, "defer", ""},
		{`{}`, `{"condition":42}`, "defer", ""},
		{`{}`, `{"condition":"   "}`, "defer", ""},
		{`{}`, `{"condition":"a�"}`, "defer", ""},
	} {
		next, kind, err := goalWrite(parse(c.meta), parse(c.body), 7)
		got := kind
		if err != nil {
			got = "defer"
		}
		if got != c.kind || (err == nil && string(jsonx.Marshal(next)) != c.want) {
			t.Errorf("%s %s: got %s %s, want %s %s", c.meta, c.body, got, jsonx.Marshal(next), c.kind, c.want)
		}
	}
	if s, ok := cutUnits(strings.Repeat("a", 3999)+"😀", 4000); ok {
		t.Errorf("a cut through a pair: %q", s[3990:])
	}
	if s, ok := cutUnits(strings.Repeat("a", 3998)+"😀b", 4000); !ok || s != strings.Repeat("a", 3998)+"😀" {
		t.Errorf("a cut after a pair: %v", ok)
	}
	if s, ok := cutUnits("😀", 4000); !ok || s != "😀" {
		t.Errorf("short: %q", s)
	}
}
