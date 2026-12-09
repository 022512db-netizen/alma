package herdr

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ncruces/go-sqlite3"
)

// delete-chat.test.ts, every file in a temp home.

const (
	delID    = "0b3f6a5e-1c2d-4e5f-8a9b-0c1d2e3f4a5b"
	delOther = "9f8e7d6c-5b4a-4392-8170-6f5e4d3c2b1a"
)

type delHome struct {
	t    *testing.T
	home string
}

func newDelHome(t *testing.T) *delHome { return &delHome{t, t.TempDir()} }

func (h *delHome) put(rel string) string {
	p := filepath.Join(h.home, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		h.t.Fatal(err)
	}
	return p
}

func (h *delHome) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(h.home, filepath.FromSlash(rel)))
	return err == nil
}

func (h *delHome) places() SessionRecordPlaces {
	return SessionRecordPlaces{Claude: []string{filepath.Join(h.home, ".claude")}, Agy: []string{filepath.Join(h.home, ".gemini", "antigravity-cli")}, Home: h.home}
}

func TestSessionRecordAgents(t *testing.T) {
	for _, a := range []string{"claude", "agy", "pi", "omp"} {
		if !hasSessionRecord(a) {
			t.Error(a)
		}
	}
	if hasSessionRecord("codex") || hasSessionRecord("") {
		t.Error("codex or no agent")
	}
	if !safeSessionID(delID) {
		t.Error(delID)
	}
	for _, id := range []string{"../etc", "a/b/c/d/e", "*", "..", "abc..def"} {
		if safeSessionID(id) {
			t.Error(id)
		}
	}
}

func TestDeleteClaudeSessionRecord(t *testing.T) {
	h := newDelHome(t)
	h.put(".claude/projects/-Users-me-app/" + delID + ".jsonl")
	h.put(".claude/projects/-Users-me-app/" + delID + "/subagents/agent-1.jsonl")
	h.put(".claude/projects/-Users-me-other/" + delOther + ".jsonl")
	h.put(".claude/projects/-Users-me-app/" + delOther + ".jsonl")
	h.put(".claude/file-history/" + delID + "/a@v1")
	h.put(".claude/session-env/" + delID + "/env")
	h.put(".claude/todos/" + delID + "-agent-" + delID + ".json")
	h.put(".claude/todos/" + delOther + "-agent-" + delOther + ".json")
	if removed := DeleteSessionRecord("claude", delID, h.places()); len(removed) != 5 {
		t.Fatal(removed)
	}
	for _, gone := range []string{"projects/-Users-me-app/" + delID + ".jsonl", "projects/-Users-me-app/" + delID, "file-history/" + delID, "todos/" + delID + "-agent-" + delID + ".json"} {
		if h.exists(".claude/" + gone) {
			t.Error("left", gone)
		}
	}
	for _, kept := range []string{"projects/-Users-me-app/" + delOther + ".jsonl", "projects/-Users-me-other/" + delOther + ".jsonl", "todos/" + delOther + "-agent-" + delOther + ".json"} {
		if !h.exists(".claude/" + kept) {
			t.Error("deleted", kept)
		}
	}
}

func TestDeleteAgySessionRecord(t *testing.T) {
	h := newDelHome(t)
	dir := ".gemini/antigravity-cli"
	h.put(dir + "/conversations/" + delID + ".db")
	h.put(dir + "/conversations/" + delID + ".db-wal")
	h.put(dir + "/implicit/" + delID + ".pb")
	h.put(dir + "/brain/" + delID + "/.system_generated/logs/overview.txt")
	h.put(dir + "/conversations/" + delOther + ".db")
	file := filepath.Join(h.home, filepath.FromSlash(dir), "conversation_summaries.db")
	db, err := sqlite3.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id text PRIMARY KEY, title text);
		INSERT INTO conversation_summaries VALUES ('` + delID + `', 'a'), ('` + delOther + `', 'b')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if removed := DeleteSessionRecord("agy", delID, h.places()); len(removed) != 4 {
		t.Fatal(removed)
	}
	if h.exists(dir+"/brain/"+delID) || !h.exists(dir+"/conversations/"+delOther+".db") {
		t.Fatal("wrong files")
	}
	db, err = sqlite3.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st, _, err := db.Prepare("SELECT conversation_id FROM conversation_summaries")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var left []string
	for st.Step() {
		left = append(left, st.ColumnText(0))
	}
	if !reflect.DeepEqual(left, []string{delOther}) {
		t.Fatal(left)
	}
}

func TestDeletePiSessionRecord(t *testing.T) {
	h := newDelHome(t)
	a := h.put(".pi/agent/sessions/--Users-me-app--/2026-12-07T10-00-00-000Z_" + delID + ".jsonl")
	h.put(".pi/agent/sessions/--Users-me-app--/2026-12-07T11-00-00-000Z_" + delOther + ".jsonl")
	if got := SessionRecordPaths("pi", delID, h.places()); !reflect.DeepEqual(got, []string{a}) {
		t.Fatal(got)
	}
	b := h.put(".omp/agent/sessions/x/2026_" + delOther + ".jsonl")
	if got := SessionRecordPaths("omp", b, h.places()); !reflect.DeepEqual(got, []string{b}) {
		t.Fatal(got)
	}
	outside := h.put("notes/" + delID + ".jsonl")
	if got := SessionRecordPaths("pi", outside, h.places()); len(got) != 0 {
		t.Fatal(got)
	}
	sneaky := filepath.Join(h.home, ".pi/agent/sessions/../../../notes", delID+".jsonl")
	if got := SessionRecordPaths("pi", sneaky, h.places()); len(got) != 0 {
		t.Fatal(got)
	}
	DeleteSessionRecord("pi", delID, h.places())
	if _, err := os.Stat(a); err == nil {
		t.Fatal("pi session left")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("deleted outside pi's folders")
	}
}

func TestSessionRecordNothingOutside(t *testing.T) {
	h := newDelHome(t)
	h.put(".claude/projects/p/secret.jsonl")
	if got := SessionRecordPaths("claude", "..", h.places()); len(got) != 0 {
		t.Fatal(got)
	}
	if got := SessionRecordPaths("agy", "../../x", h.places()); len(got) != 0 {
		t.Fatal(got)
	}
	if got := SessionRecordPaths("codex", delID, h.places()); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestDeleteChatMirrorsNode(t *testing.T) {
	src := readNodeSource(t, "delete-chat.ts")
	for _, line := range []string{
		"const SAFE_ID = /^[A-Za-z0-9][A-Za-z0-9._-]{5,127}$/;",
		"return agent === 'claude' || agent === 'agy' || agent === 'pi' || agent === 'omp';",
		"return SAFE_ID.test(id) && !id.includes('..');",
		"if (file.endsWith('.jsonl') && roots.some(r => within(r, file))) add(file);",
		"if (f.isFile() && (f.name === `${session}.jsonl` || f.name.endsWith(`_${session}.jsonl`))) add(path.join(root, d.name, f.name));",
		"for (const ext of ['.db', '.db-wal', '.db-shm', '.pb']) add(path.join(dir, 'conversations', session + ext));",
		"add(path.join(dir, 'annotations', `${session}.pbtxt`));",
		"if (f.isFile() && f.name.startsWith(`${session}-agent-`) && f.name.endsWith('.json')) add(path.join(dir, 'todos', f.name));",
		"DELETE FROM conversation_summaries WHERE conversation_id = ?",
	} {
		if !strings.Contains(src, line) {
			t.Errorf("delete-chat.ts no longer has %q", line)
		}
	}
}
