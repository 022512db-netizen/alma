package herdr

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func agyDBFile(t *testing.T, dir string, rows ...[]any) {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(dir, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE `conversation_summaries` (`conversation_id` text,`title` text NOT NULL DEFAULT \"\",`preview` text NOT NULL DEFAULT \"\",`step_count` integer NOT NULL DEFAULT 0,`last_modified_time` datetime NOT NULL,`workspace_uris` text NOT NULL,`parent_conversation_id` text NOT NULL DEFAULT \"\",`nesting_depth` integer NOT NULL DEFAULT 0,PRIMARY KEY (`conversation_id`))"); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?,?,?,?,?,?,?,?)`, r...); err != nil {
			t.Fatal(err)
		}
	}
}

// agy's conversations of a workspace's folder list as past chats, by the
// folder in their workspace URIs (Discord: Cerk).
func TestAgyPastSessions(t *testing.T) {
	now := float64(1797772400000) // 2026-12-20 13:13:20 UTC
	d1, d2 := t.TempDir(), t.TempDir()
	agyDBFile(t, d1,
		[]any{"a1", "Analyze Probe", "Analyze Probe", 6, "2026-12-20 13:13:03.621627+00:00", `["file:///w"]`, "", 0},
		[]any{"a2", "", "  Reply   with ok ", 4, "2026-12-20 13:12:48.55062+00:00", `["file:///x","file:///w/"]`, "", 0},
		[]any{"a3", "Sub", "", 3, "2026-12-20 13:12:00+00:00", `["file:///w"]`, "a1", 1}, // a sub-agent's
		[]any{"a4", "Empty", "", 0, "2026-12-20 13:12:00+00:00", `["file:///w"]`, "", 0}, // no steps
		[]any{"a5", "", "", 2, "2026-12-20 13:12:00+00:00", `["file:///w"]`, "", 0},      // no title
		[]any{"a6", "Old", "", 2, "2026-01-01 00:00:00+00:00", `["file:///w"]`, "", 0},   // too old
		[]any{"a7", "Other", "", 2, "2026-12-20 13:12:00+00:00", `["file:///y"]`, "", 0}, // another folder
		[]any{"a8", "Space", "", 2, "2026-12-20 13:11:00+00:00", `["file:///my%20dir"]`, "", 0},
		[]any{"a9", "Bad", "", 2, "2026-12-20 13:11:00+00:00", `not json`, "", 0},
	)
	agyDBFile(t, d2, []any{"a1", "Again", "", 2, "2026-12-20 13:13:10+00:00", `["file:///w"]`, "", 0})
	got := AgyPastSessions([]string{filepath.Join(d1, "missing"), d1, d2}, []string{"/w", "/my dir"}, now, PastPerFolder)
	show := func(l []PastSession) string {
		var out []string
		for _, s := range l {
			out = append(out, s.Agent+":"+s.Session+":"+s.Title)
		}
		return strings.Join(out, " | ")
	}
	if s := show(got["/w"]); s != "agy:a1:Analyze Probe | agy:a2:Reply with ok" {
		t.Fatal(s)
	}
	if s := show(got["/my dir"]); s != "agy:a8:Space" {
		t.Fatal(s)
	}
	if got["/w"][0].Updated != 1797772383622 {
		t.Fatal(got["/w"][0].Updated)
	}
	if len(AgyPastSessions([]string{d1}, nil, now, PastPerFolder)) != 0 {
		t.Fatal("no folders, no sessions")
	}
	chats := PastChats([]PastFolder{{"w1", "W", "/w"}}, PastFinders{
		Claude: func(string) []PastSession { return nil },
		Codex:  func([]string) map[string][]PastSession { return nil },
		Agy: func(fs []string) map[string][]PastSession {
			return AgyPastSessions([]string{d1}, fs, now, PastPerFolder)
		},
	}, map[string]bool{"agy\na2": true})
	if len(chats) != 1 || chats[0].Val("id") != "past:agy:a1" || chats[0].Val("agent") != "agy" {
		t.Fatal(chats)
	}
}

// The sleep paths read the decorated snapshot, where an agent recognised
// only by the decoration (agy) is named; the raw one stays for folders
// (Discord: Cerk).
func TestCallRouterCurrentPanes(t *testing.T) {
	raw := jobj(t, `{"panes":[{"pane_id":"w1:p1"}]}`)
	cur := jobj(t, `{"panes":[{"pane_id":"w1:p1","agent":"agy"}]}`)
	r := &CallRouter{}
	r.RawSnapshot = func() *jsonx.Object { return raw }
	r.Snapshot = func() *jsonx.Object { return cur }
	if p := objOf(r.currentPanes()[0]); p.Val("agent") != "agy" {
		t.Fatal(p)
	}
	if p := objOf(r.snapshotPanes()[0]); p.Val("agent") != nil {
		t.Fatal(p)
	}
	r.Snapshot = func() *jsonx.Object { return nil }
	if l := r.currentPanes(); len(l) != 1 {
		t.Fatal(l)
	}
}
