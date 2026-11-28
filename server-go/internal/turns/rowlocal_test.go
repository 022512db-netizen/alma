package turns

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestLocalRowKillSwitch(t *testing.T) {
	if !localRowInGo() {
		t.Fatal("Go writes the first/stopped rows by default")
	}
	for _, k := range []string{"ALMA_NODE_GEN_LOCAL_ROW", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, "1")
			if localRowInGo() {
				t.Fatalf("%s=1 keeps the rows in Node", k)
			}
		})
	}
}

func TestMarkPartsStopped(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{"id":"m","role":"assistant","parts":[{"type":"text","text":"a","state":"streaming"},{"type":"reasoning","text":"r","state":"streaming"},` +
			`{"type":"tool-Bash","toolCallId":"c","state":"input-available","input":{}},{"type":"dynamic-tool","state":"approval-requested"},` +
			`{"type":"tool-Read","state":"output-available","output":"x"},{"type":"text","text":"b","state":"done"}],"metadata":{"k":1}}`,
			`{"id":"m","role":"assistant","parts":[{"type":"text","text":"a","state":"done"},{"type":"reasoning","text":"r","state":"done"},` +
				`{"type":"tool-Bash","toolCallId":"c","state":"output-error","input":{},"errorText":"Generation stopped"},{"type":"dynamic-tool","state":"output-error","errorText":"Generation stopped"},` +
				`{"type":"tool-Read","state":"output-available","output":"x"},{"type":"text","text":"b","state":"done"}],"metadata":{"k":1}}`},
		// Nothing to settle: the snapshot as it was.
		{`{"id":"m","parts":[{"type":"text","text":"a"}]}`, `{"id":"m","parts":[{"type":"text","text":"a"}]}`},
		{`{"id":"m","parts":[]}`, `{"id":"m","parts":[]}`},
		{`{"id":"m"}`, `{"id":"m"}`},
	}
	for _, c := range cases {
		got, ok := markPartsStopped([]byte(c.in), "Generation stopped")
		if !ok || string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.in, got, c.want)
		}
	}
	if _, ok := markPartsStopped([]byte(`[1]`), "x"); ok {
		t.Error("not a message")
	}
}

func TestTotalAnnotatedReasoningSeconds(t *testing.T) {
	if s := totalAnnotatedReasoningSeconds([]byte(`{"parts":[{"type":"reasoning","reasoningDurationMs":1200},{"type":"text","reasoningDurationMs":9000},{"type":"reasoning","reasoningDurationMs":-5},{"type":"reasoning","reasoningDurationMs":300}]}`)); s == nil || *s != 1.5 {
		t.Fatalf("sum: %v", s)
	}
	if s := totalAnnotatedReasoningSeconds([]byte(`{"parts":[{"type":"reasoning","text":"r"}]}`)); s != nil {
		t.Fatalf("none: %v", *s)
	}
}

func TestAppendInsertOptions(t *testing.T) {
	if got := string(jsonx.Marshal(appendInsertOptions([]string{"a", "b"}))); got != `{"parentId":"b","slotId":null,"depth":2,"appendToActivePath":true}` {
		t.Fatal(got)
	}
	if got := string(jsonx.Marshal(appendInsertOptions(nil))); got != `{"parentId":null,"slotId":null,"depth":0,"appendToActivePath":true}` {
		t.Fatal(got)
	}
	if !sameJSON([]byte(`{"a":1,"b":null}`), []byte(`{"b":null,"a":1.0}`)) || sameJSON([]byte(`{"depth":1}`), []byte(`{"depth":2}`)) {
		t.Fatal("sameJSON")
	}
}

type fakeRowStore struct{ marked []string }

func (*fakeRowStore) InsertTurnAssistant(context.Context, string, string, []byte, []byte, *float64) (*jsonx.Object, bool) {
	return nil, false
}
func (*fakeRowStore) StopTurnAssistant(context.Context, string, []byte) *jsonx.Object { return nil }
func (f *fakeRowStore) MarkReasoningDuration(_ context.Context, id string, s float64) bool {
	f.marked = append(f.marked, fmt.Sprintf("%s=%v", id, s))
	return true
}

// The `read` op in Go: the turn's bubble as stored, nil for none or a
// user row; Node's op without TouchPush or under the kill switch.
func TestReadRowGo(t *testing.T) {
	db := routetest.DB(t, `CREATE TABLE chat_messages (id TEXT PRIMARY KEY, message TEXT);`)
	if _, err := db.Exec(`INSERT INTO chat_messages VALUES ('th--a', '{"id":"a","role":"assistant","parts":[{"type":"text","text":"so far"}]}'), ('th--u', '{"id":"u","role":"user","parts":[]}')`); err != nil {
		t.Fatal(err)
	}
	r := &Runner{DB: func() *sql.DB { return db }, Threads: &fakeThreads{}, TurnRows: &fakeRowStore{}}
	tr := &turn{r: r, p: &nodebridge.TurnPrepareResponse{TurnID: "tu", ThreadID: "th", TouchPush: true}, storageID: "th--a"}
	m, ok := tr.readRowGo()
	if !ok || m == nil || m.Role != "assistant" || len(m.Parts) != 1 || m.Parts[0].Text != "so far" {
		t.Fatalf("assistant row: %v %+v", ok, m)
	}
	for id, why := range map[string]string{"th--u": "a user row", "th--gone": "no row"} {
		tr.storageID = id
		if m, ok := tr.readRowGo(); !ok || m != nil {
			t.Errorf("%s: %v %+v", why, ok, m)
		}
	}
	tr.storageID = "th--a"
	tr.p.TouchPush = false
	if _, ok := tr.readRowGo(); ok {
		t.Error("without TouchPush the op's answer carries the abort: Node's")
	}
	tr.p.TouchPush = true
	t.Setenv("ALMA_NODE_GEN_LOCAL_ROW", "1")
	if _, ok := tr.readRowGo(); ok {
		t.Error("kill switch: Node's op")
	}
}
