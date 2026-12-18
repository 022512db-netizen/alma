package turns

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func jsObj(t *testing.T, s string) *jsjson.Object {
	t.Helper()
	v, err := jsjson.Decode([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.(*jsjson.Object)
}

func jsList(t *testing.T, s string) []any {
	t.Helper()
	v, err := jsjson.Decode([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func jsText(v any) string { b, _ := jsjson.Marshal(v); return string(b) }

func TestApplySubagentDelta(t *testing.T) {
	parts := jsList(t, `[{"type":"text","text":"he"},{"type":"tool-Read","toolCallId":"c1","state":"input-streaming"}]`)
	for _, d := range []string{
		`{"type":"text_append","partIndex":0,"text":"llo"}`,
		`{"type":"text_done","partIndex":0}`,
		`{"type":"tool_input_append","partIndex":1,"inputKey":"path","text":"/a"}`,
		`{"type":"tool_input_append","partIndex":1,"inputKey":"path","text":"/b"}`,
		`{"type":"part_update","partIndex":-1,"toolCallId":"c1","updates":{"state":"input-available"}}`,
		`{"type":"tool_output_set","partIndex":1,"output":"ok","state":"output-available","errorText":""}`,
		`{"type":"part_add","part":{"type":"reasoning","text":"r"}}`,
		`{"type":"text_append","partIndex":2,"text":"!"}`,
		`{"type":"text_append","partIndex":1,"text":"ignored"}`,
		`{"type":"bogus","partIndex":0}`,
	} {
		parts = applyDelta(parts, jsObj(t, d))
	}
	want := `[{"type":"text","text":"hello","state":"done"},{"type":"tool-Read","toolCallId":"c1","state":"output-available","input":{"path":"/a/b"},"output":"ok"},{"type":"reasoning","text":"r!"}]`
	if got := jsText(parts); got != want {
		t.Errorf("parts\n got %s\nwant %s", got, want)
	}
}

func TestStorageTruncation(t *testing.T) {
	dir := t.TempDir()
	s := (&Runner{}).newSubagentStream(subagentStreamCtx{}, dir, true)
	big := strings.Repeat("x", storedToolOutputMax+10)

	// A string output: cut, the suffix naming the spill file.
	v, changed := s.truncateField(big)
	str, _ := v.(string)
	if !changed || !strings.HasPrefix(str, strings.Repeat("x", storedToolOutputMax)+"\n\n[TRUNCATED for storage: 50010 → 50000 chars; full output saved to ") {
		t.Fatalf("string: %v %.120q", changed, str[storedToolOutputMax:])
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !strings.HasPrefix(files[0].Name(), "storage-output-") || !strings.HasSuffix(files[0].Name(), ".log") {
		t.Errorf("spill files %v", files)
	}
	if !strings.Contains(str, filepath.Join(dir, files[0].Name())+" — read it with Read offset/limit or grep]") {
		t.Errorf("pointer %q", str[storedToolOutputMax:])
	}

	// Compacted output is not spilled again.
	v, _ = s.truncateField("[alma compacted]" + big)
	if str := v.(string); strings.Contains(str, "full output saved") || !strings.HasSuffix(str, "[TRUNCATED for storage: 50026 → 50000 chars]") {
		t.Errorf("compacted %q", str[storedToolOutputMax:])
	}

	// Object keys; images kept; the serialized-size cap.
	o := jsjson.Obj("stdout", big, "exitCode", 0.0)
	v, changed = s.truncateField(o)
	if !changed || !strings.Contains(v.(*jsjson.Object).GetString("stdout"), "[TRUNCATED for storage: 50010 → 50000 chars; full output saved to ") {
		t.Errorf("stdout not cut")
	}
	if o.GetString("stdout") != big {
		t.Errorf("input mutated")
	}
	img := jsjson.Obj("is_image", true, "image_base64", big+big+big)
	if _, changed := s.truncateField(img); changed {
		t.Errorf("image truncated")
	}
	img2 := jsjson.Obj("content", []any{jsjson.Obj("type", "image", "data", big)}, "extra", big+big)
	if _, changed := s.truncateField(img2); changed {
		t.Errorf("content image truncated")
	}
	whole := jsjson.Obj("blob", big+big)
	v, changed = s.truncateField(whole)
	if str, ok := v.(string); !changed || !ok || !strings.HasSuffix(str, "\n\n[TRUNCATED for storage: 100031 chars]") || utf16Len(str) != storedToolOutputMax+len("\n\n[TRUNCATED for storage: 100031 chars]") {
		t.Errorf("whole %v %T", changed, v)
	}
	if _, changed := s.truncateField(jsjson.Obj("blob", "small")); changed {
		t.Errorf("small changed")
	}

	// UTF-16 counting: a string of astral characters.
	astral := strings.Repeat("😀", storedToolOutputMax/2+1)
	v, changed = s.truncateField(astral)
	if !changed || !strings.HasPrefix(v.(string), strings.Repeat("😀", storedToolOutputMax/2)+"\n\n[TRUNCATED for storage: 50002 → 50000 chars") {
		t.Errorf("astral")
	}

	// Messages: assistant tool parts only, computer-use exempt.
	msg := jsjson.Obj("id", "m", "role", "assistant", "parts", []any{
		jsjson.Obj("type", "text", "text", big),
		jsjson.Obj("type", "tool-Bash", "output", big),
		jsjson.Obj("type", "tool-computer-use__shot", "output", big),
	})
	tm := s.truncateMessage(msg)
	ps := mustGet(tm, "parts").([]any)
	if ps[0].(*jsjson.Object).GetString("text") != big || ps[2].(*jsjson.Object).GetString("output") != big || ps[1].(*jsjson.Object).GetString("output") == big {
		t.Errorf("message truncation")
	}
	if mustGet(msg, "parts").([]any)[1].(*jsjson.Object).GetString("output") != big {
		t.Errorf("message mutated")
	}
	user := jsjson.Obj("role", "user", "parts", []any{jsjson.Obj("type", "tool-Bash", "output", big)})
	if s.truncateMessage(user) != user {
		t.Errorf("user message changed")
	}

	// Broadcast deltas: by the part's type before the deltas; unknown parts cut.
	types := []any{"text", "tool-computer-use__x", "tool-Bash"}
	at := func(i int) any {
		if i < len(types) {
			return types[i]
		}
		return nil
	}
	deltas := []any{
		jsjson.Obj("type", "tool_output_set", "partIndex", 1.0, "output", big),
		jsjson.Obj("type", "tool_output_set", "partIndex", 2.0, "output", big),
		jsjson.Obj("type", "tool_output_set", "partIndex", 7.0, "output", big),
		jsjson.Obj("type", "part_add", "part", jsjson.Obj("type", "tool-Grep", "output", big)),
		jsjson.Obj("type", "part_add", "part", jsjson.Obj("type", "text", "output", big)),
		jsjson.Obj("type", "text_append", "partIndex", 0.0, "text", big),
	}
	out := s.truncateDeltas(deltas, at)
	cut := func(i int) bool {
		d := out[i].(*jsjson.Object)
		if d.GetString("type") == "part_add" {
			return mustGet(d, "part").(*jsjson.Object).GetString("output") != big
		}
		if d.GetString("type") == "text_append" {
			return d.GetString("text") != big
		}
		return d.GetString("output") != big
	}
	for i, want := range []bool{false, true, true, true, false, false} {
		if cut(i) != want {
			t.Errorf("delta %d cut=%v", i, cut(i))
		}
	}
}

const subagentSchema = `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, updated_at TEXT);
CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, parent_id TEXT, slot_id TEXT, depth INTEGER, parent_tool_call_id TEXT, message TEXT, timestamp TEXT, metadata TEXT, created_at TEXT, updated_at TEXT);
CREATE TABLE gallery_images (id TEXT PRIMARY KEY, message_id TEXT);
INSERT INTO chat_threads VALUES ('th', 'old');`

// The run's model and effort go on its row and its events, for the Task
// card (Discord: xiaoyumuxi).
func TestSubagentStreamModelLabel(t *testing.T) {
	db := routetest.DB(t, subagentSchema)
	r := &Runner{DB: func() *sql.DB { return db }, Threads: &recThreads{},
		RowReindex: func(context.Context, *sql.DB, string) (bool, error) { return true, nil }}
	c := subagentStreamCtx{TaskID: "t1", ThreadID: "th", ParentMessageID: "th--p", ParentToolCallID: "call1", SubagentMessageID: "subagent-t1-6",
		Model: "p1:helium-2", Effort: "high"}
	if got, _ := jsjson.Marshal(c.js()); !strings.Contains(string(got), `"model":"p1:helium-2","reasoningEffort":"high"`) {
		t.Fatalf("context %s", got)
	}
	r.newSubagentStream(c, t.TempDir(), true).Added(jsObj(t, `{"id":"subagent-t1-6","role":"assistant","parts":[]}`))
	var meta string
	db.QueryRow(`SELECT metadata FROM chat_messages WHERE id = 'th--subagent-t1-6'`).Scan(&meta)
	if meta != `{"subagentTaskId":"t1","subagentParentMessageId":"th--p","subagentModel":"p1:helium-2","subagentEffort":"high"}` {
		t.Fatalf("metadata %s", meta)
	}
}

func TestSubagentStreamFlow(t *testing.T) {
	db := routetest.DB(t, subagentSchema)
	th := &recThreads{}
	var reindexed []string
	r := &Runner{DB: func() *sql.DB { return db }, Threads: th,
		RowReindex: func(_ context.Context, _ *sql.DB, id string) (bool, error) {
			reindexed = append(reindexed, id)
			return true, nil
		}}
	c := subagentStreamCtx{TaskID: "t1", ThreadID: "th", ParentMessageID: "th--p", ParentToolCallID: "call1", SubagentMessageID: "subagent-t1-5"}
	s := r.newSubagentStream(c, t.TempDir(), true)
	row := func() (msg, meta, ptc, upd string) {
		db.QueryRow(`SELECT message, metadata, parent_tool_call_id, updated_at FROM chat_messages WHERE id = 'th--subagent-t1-5'`).Scan(&msg, &meta, &ptc, &upd)
		return
	}

	s.Added(jsObj(t, `{"id":"subagent-t1-5","role":"assistant","parts":[]}`))
	msg, meta, ptc, _ := row()
	if msg != `{"id":"subagent-t1-5","role":"assistant","parts":[]}` || meta != `{"subagentTaskId":"t1","subagentParentMessageId":"th--p"}` || ptc != "call1" {
		t.Fatalf("added row %q %q %q", msg, meta, ptc)
	}
	var thUpd string
	db.QueryRow(`SELECT updated_at FROM chat_threads WHERE id='th'`).Scan(&thUpd)
	if thUpd == "old" {
		t.Errorf("thread updated_at not bumped")
	}
	if len(reindexed) != 1 {
		t.Errorf("added reindex %v", reindexed)
	}
	if !r.HasLiveSubagents("th") || r.HasLiveSubagents("other") {
		t.Errorf("live")
	}

	// seq 1, 2 apply; 4 is a gap; 2 again is stale. The first delta writes
	// (no write yet), the second is inside the second and does not.
	s.Delta(jsList(t, `[{"type":"part_add","seq":2,"part":{"type":"text","text":"a"}},{"type":"text_append","seq":3,"partIndex":0,"text":"b"},{"type":"text_append","seq":1,"partIndex":0,"text":"z"}]`))
	msg, _, _, upd := row()
	if msg != `{"id":"subagent-t1-5","role":"assistant","parts":[{"type":"text","text":"ab"}]}` {
		t.Errorf("seq 1 (no part) ignored, 2+3 applied: %s", msg)
	}
	if upd == "" {
		t.Errorf("delta write sets updated_at")
	}
	s.Delta(jsList(t, `[{"type":"text_append","seq":6,"partIndex":0,"text":"GAP"},{"type":"text_append","seq":3,"partIndex":0,"text":"OLD"},{"type":"text_append","seq":4,"partIndex":0,"text":"c"}]`))
	if msg, _, _, _ := row(); !strings.Contains(msg, `"ab"`) {
		t.Errorf("throttled write happened: %s", msg)
	}
	snaps := r.LiveSubagentSnapshots("th")
	if len(snaps) != 1 || jsText(snaps[0]) != `{"context":{"taskId":"t1","threadId":"th","parentMessageId":"th--p","parentToolCallId":"call1","subagentMessageId":"subagent-t1-5"},"lastSeq":4,"message":{"id":"subagent-t1-5","role":"assistant","parts":[{"type":"text","text":"abc"}]}}` {
		t.Errorf("snapshot %s", jsText(snaps))
	}
	s.lastWrite = time.Now().Add(-2 * time.Second)
	s.Delta(jsList(t, `[{"type":"text_append","seq":5,"partIndex":0,"text":"d"}]`))
	if msg, _, _, _ := row(); !strings.Contains(msg, `"abcdGAP"`) {
		t.Errorf("write after gap drained: %s", msg)
	}
	if len(reindexed) != 1 {
		t.Errorf("deltas skip FTS: %v", reindexed)
	}

	s.Completed(jsObj(t, `{"id":"subagent-t1-5","role":"assistant","parts":[{"type":"text","text":"done"}]}`))
	if msg, _, _, _ := row(); !strings.Contains(msg, `"done"`) {
		t.Errorf("completed row %s", msg)
	}
	if len(reindexed) != 2 || r.HasLiveSubagents("th") || len(r.LiveSubagentSnapshots("th")) != 0 {
		t.Errorf("after completed: %v", reindexed)
	}
	th.mu.Lock()
	sent := append([]sentBroadcast(nil), th.sent...)
	th.mu.Unlock()
	var kinds []string
	for _, g := range sent {
		kinds = append(kinds, g.typ)
	}
	if strings.Join(kinds, ",") != "subagent_message_added,subagent_message_delta,subagent_message_delta,subagent_message_delta,subagent_message_completed" {
		t.Errorf("broadcasts %v", kinds)
	}
	if !strings.HasPrefix(sent[4].data, `{"context":{"taskId":"t1"`) || !strings.Contains(sent[4].data, `"deltas":[],"finalMessage":`) {
		t.Errorf("completed frame %s", sent[4].data)
	}

	// A delta or completed with no row writes nothing (updateMessageContent).
	c2 := c
	c2.SubagentMessageID = "subagent-t1-9"
	s2 := r.newSubagentStream(c2, t.TempDir(), true)
	s2.Delta(jsList(t, `[{"type":"part_add","seq":1,"part":{"type":"text","text":"x"}}]`))
	s2.Completed(jsObj(t, `{"id":"subagent-t1-9","role":"assistant","parts":[]}`))
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE id = 'th--subagent-t1-9'`).Scan(&n)
	if n != 0 || len(reindexed) != 2 {
		t.Errorf("row without added: %d %v", n, reindexed)
	}

	// Without a parent tool call: broadcasts only, no accumulator.
	c3 := c
	c3.ParentToolCallID, c3.SubagentMessageID = "", "subagent-t1-10"
	s3 := r.newSubagentStream(c3, t.TempDir(), true)
	s3.Added(jsObj(t, `{"id":"subagent-t1-10","role":"assistant","parts":[]}`))
	db.QueryRow(`SELECT COUNT(*) FROM chat_messages WHERE id = 'th--subagent-t1-10'`).Scan(&n)
	if n != 0 || r.HasLiveSubagents("th") {
		t.Errorf("no parent tool call: row %d", n)
	}
	if last := th.sent[len(th.sent)-1].data; strings.Contains(last, "parentToolCallId") {
		t.Errorf("empty parentToolCallId sent: %s", last)
	}
}
