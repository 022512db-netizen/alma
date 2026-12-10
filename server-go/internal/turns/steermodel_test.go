package turns

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestModelSwitched(t *testing.T) {
	for _, c := range []struct{ start, now, want string }{
		{"p:old", "p:new", "p:new"},
		{"p:old", "p:old", ""},
		{"", "p:new", ""}, // never read at the start: no switch claimed
		{"p:old", "", ""}, // unreadable now
	} {
		if got := modelSwitched(c.start, c.now); got != c.want {
			t.Errorf("modelSwitched(%q, %q) = %q, want %q", c.start, c.now, got, c.want)
		}
	}
}

// A model switched mid-turn, then a steer (Discord: jym): the fold sees the
// switch, and the follow-up turn the steer starts runs on the new model,
// not the turn's.
func TestSteerAfterModelSwitch(t *testing.T) {
	t.Setenv("ALMA_NODE_TURN_SETTLE", "")
	t.Setenv("ALMA_NODE_TURN_FINISH", "")
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, model TEXT, is_generating INTEGER NOT NULL DEFAULT 0, updated_at TEXT);`)
	if _, err := db.Exec(`INSERT INTO chat_threads (id, model) VALUES ('th1', 'p:old')`); err != nil {
		t.Fatal(err)
	}
	starter := &fakeStarter{}
	r := &Runner{DB: func() *sql.DB { return db }, Threads: &fakeThreads{}, Starter: starter}
	r.GenEntry = func(string) (string, string, bool) { return "", "", false }
	r.SteerQueue = func(string) []string { return []string{"s1"} }
	tr := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "turn1", ThreadID: "th1", ProviderID: "p", ModelID: "old"}}
	tr.startModel = tr.threadModelNow()
	if tr.startModel != "p:old" {
		t.Fatalf("start model %q", tr.startModel)
	}
	if got := tr.steerModelSwitch(); got != "" {
		t.Fatalf("no switch yet, got %q", got)
	}
	if _, err := db.Exec(`UPDATE chat_threads SET model = 'p:new' WHERE id = 'th1'`); err != nil {
		t.Fatal(err)
	}
	if got := tr.steerModelSwitch(); got != "p:new" {
		t.Fatalf("switch = %q, want p:new", got)
	}
	s := &nodebridge.TurnSettle{FollowUp: true, Steers: []string{"s1"}}
	tr.settled(s, &nodebridge.TurnEndStateResponse{OK: true, Settled: "go", FollowUpModel: "p:old"})
	if len(starter.sent) != 1 {
		t.Fatalf("follow-ups sent: %d", len(starter.sent))
	}
	var frame struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(starter.sent[0], &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Data["model"] != "p:new" || frame.Data["source"] != "steering-followup" {
		t.Fatalf("follow-up frame %s", starter.sent[0])
	}
}
