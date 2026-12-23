package memories

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const activityMeta = `"metadata":{"source":"auto","activitySource":"activity_session","activitySessionId":"s1"}`

// What screen activity taught is listed, counted and cleared apart from the
// other memories (Discord: jym).
func TestActivityMemoriesApart(t *testing.T) {
	e := ssetup(t)
	chat := e.add(t, `{"content":"likes tea","threadId":"t1","metadata":{"source":"auto"}}`)
	mine := e.add(t, `{"content":"said \"activitySource\":\"activity_session\"","metadata":{"note":"\"activitySource\":\"activity_session\""}}`)
	act := e.add(t, `{"content":"edits main.go",`+activityMeta+`}`)
	ids := func(q string) string {
		o := routetest.Obj(t, e.reg, "GET", "/api/memories?limit=10"+q, "", 200)
		var out []string
		for _, m := range o.Val("items").([]any) {
			out = append(out, m.(*jsonx.Object).Val("id").(string))
		}
		if int(o.Val("total").(float64)) != len(out) {
			t.Fatalf("%s: total %v of %d", q, o.Val("total"), len(out))
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	sorted := func(s ...string) string { sort.Strings(s); return strings.Join(s, ",") }
	if got := ids(""); got != sorted(chat, mine, act) {
		t.Fatalf("all: %s", got)
	}
	if got := ids("&from=activity"); got != act {
		t.Fatalf("activity: %s", got)
	}
	if got := ids("&from=chat"); got != sorted(chat, mine) {
		t.Fatalf("others: %s", got)
	}
	if got := ids("&from=chat&threadId=t1"); got != chat {
		t.Fatalf("others of t1: %s", got)
	}
	st := routetest.Obj(t, e.reg, "GET", "/api/memories/stats", "", 200)
	if st.Val("total") != 3.0 || st.Val("activity") != 1.0 {
		t.Fatalf("stats %s", jsonx.MarshalString(st))
	}

	// Anything but the two known sources deletes nothing.
	for _, b := range []string{`{}`, `{"from":""}`, `{"from":"all"}`, `[]`, `{"from":1}`} {
		wantErr(t, e.reg, "POST", "/api/memories/clear", b, 400, `{"error":"from must be \"activity\" or \"chat\""}`)
	}
	if got := ids(""); got != sorted(chat, mine, act) {
		t.Fatalf("a refused clear deleted: %s", got)
	}
	wantErr(t, e.reg, "POST", "/api/memories/clear", `{"from":"activity"}`, 200, `{"deleted":1}`)
	if got := ids(""); got != sorted(chat, mine) {
		t.Fatalf("after the clear: %s", got)
	}
	if n := count(t, e.db, `SELECT count(*) FROM memory_embeddings`); n != 2 {
		t.Fatalf("vectors = %d", n)
	}
	if got := resultIDs(e.search(t, `{"query":"x","rewriteQuery":false}`)); len(got) != 2 {
		t.Fatalf("search still finds the cleared one: %v", got)
	}
	e.add(t, `{"content":"edits b.go",`+activityMeta+`}`)
	wantErr(t, e.reg, "POST", "/api/memories/clear", `{"from":"chat"}`, 200, `{"deleted":2}`)
	if got := ids(""); got == "" || got != ids("&from=activity") {
		t.Fatalf("after clearing the others: %s", got)
	}
}

// A turn names a memory from screen activity as one, and with
// memory.activityInChats off gets only the others, however many of the
// former score higher.
func TestActivityMemoriesInChats(t *testing.T) {
	e := rsetup(t)
	add := func(body string) {
		t.Helper()
		routetest.Obj(t, e.reg, "POST", "/api/memories", body, 201)
	}
	// Vectors are [len, .5, .25, 1]: a query of the same length scores 1.
	for i := range 6 {
		add(fmt.Sprintf(`{"content":"act%d",%s}`, i, activityMeta))
	}
	add(`{"content":"the owner likes oolong tea"}`)
	const base = `"maxRetrievedMemories":2,"similarityThreshold":0,"queryRewriting":false`
	last := func() string {
		l := e.run(t, `{"message":"qqqq","threadId":"t1"}`)
		return l[len(l)-1]
	}
	e.settings(t, `{"memory":{`+base+`}}`)
	if got := last(); !strings.Contains(got, "(from screen activity)") || strings.Contains(got, "oolong") {
		t.Fatalf("on: %s", got)
	}
	e.settings(t, `{"memory":{`+base+`,"activityInChats":false}}`)
	if got := last(); strings.Contains(got, "act0") || strings.Contains(got, "screen activity") || !strings.Contains(got, "oolong") {
		t.Fatalf("off: %s", got)
	}
}

// A merge keeps whose the memory is and where it came from.
func TestSynthesisKeepsOrigin(t *testing.T) {
	mem := func(raw string) *sleepMemory {
		v, err := jsonx.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return &sleepMemory{metadata: v}
	}
	for raw, want := range map[string][2]any{
		`{"activitySource":"activity_session"}`: {activitySource, nil},
		`{"botId":"bot_d"}`:                     {nil, "bot_d"},
		`{"source":"auto"}`:                     {nil, nil},
	} {
		m := mem(raw)
		meta, _, err := buildSynthesisMetadata([]*sleepMemory{m}, m, "permanent")
		if err != nil {
			t.Fatal(err)
		}
		if meta.Val("activitySource") != want[0] || meta.Val("botId") != want[1] {
			t.Errorf("%s: %s", raw, jsonx.MarshalString(meta))
		}
	}
}

// An MCP server as the memory knows nothing of what screen activity taught:
// that comes beside its own answer, and nothing else of Alma's does.
func TestActivityMemoriesBesideMCP(t *testing.T) {
	h := &g343Host{tools: []string{`{"name":"recall"}`}, res: `{"structuredContent":{"memories":[{"id":"m1","content":"likes tea"}]}}`}
	e := g343Setup(t, h)
	add := func(body string) {
		t.Helper()
		routetest.Obj(t, e.reg, "POST", "/api/memories", body, 201)
	}
	add(`{"content":"the owner likes oolong tea"}`)
	last := func() g343Event {
		t.Helper()
		ev := g343Events(t, e.run(t, `{"message":"qqqq","threadId":"t1"}`))
		if len(ev) != 3 || !g343Same(ev[1].RetrievedMemories, ev[2].Result.UsedMemories) {
			t.Fatalf("%+v", ev)
		}
		return ev[2]
	}
	calls := len(e.f.calls)
	if got := last(); len(got.Result.UsedMemories) != 1 || len(e.f.calls) != calls {
		t.Fatalf("with no activity memory: %+v, embeddings %d", got, len(e.f.calls)-calls)
	}
	for i := range 4 {
		add(fmt.Sprintf(`{"content":"act%d",%s}`, i, activityMeta))
	}
	got := last().Result
	// maxRetrievedMemories is 3: half of it, rounded up, beside the server's.
	if len(got.UsedMemories) != 3 || got.UsedMemories[0].Content != "likes tea" ||
		!strings.HasPrefix(got.Context, "## Relevant Memories\nThe following are memories from magpie") ||
		!strings.Contains(got.Context, "\n\n## Memories from Screen Activity\nAlma itself keeps these, apart from magpie") ||
		!strings.Contains(got.Context, "(from screen activity)") || strings.Contains(got.Context, "oolong") {
		t.Fatalf("on: %+v", got)
	}
	if len(e.rewrites) != 0 {
		t.Fatalf("rewritten: %v", e.rewrites)
	}
	// The server's failure takes nothing from them.
	h.err = errors.New("gone")
	if got := last().Result; len(got.UsedMemories) != 2 || !strings.HasPrefix(got.Context, "## Memories from Screen Activity\n") {
		t.Fatalf("server gone: %+v", got)
	}
	h.err = nil
	e.settings(t, `{"memory":{"source":"mcp","mcpServer":"magpie","maxRetrievedMemories":3,"activityInChats":false}}`)
	if got := last().Result; len(got.UsedMemories) != 1 || strings.Contains(got.Context, "Screen Activity") {
		t.Fatalf("off: %+v", got)
	}
}
