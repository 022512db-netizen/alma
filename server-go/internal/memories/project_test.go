package memories

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// Two repos of one product: a turn in one ranks its own memories first,
// the other's lower and marked as another project's (Discord: SongRenShuo).
func TestRetrieveByProject(t *testing.T) {
	e := rsetup(t)
	for _, q := range []string{
		`ALTER TABLE chat_threads ADD COLUMN workspace_id TEXT`,
		`CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, is_temporary INTEGER NOT NULL DEFAULT 0, is_session INTEGER NOT NULL DEFAULT 0, is_worktree INTEGER NOT NULL DEFAULT 0, parent_workspace_id TEXT)`,
		`INSERT INTO workspaces (id, name) VALUES ('wa', 'openidea'), ('wb', 'intellij')`,
		`INSERT INTO workspaces (id, name, is_worktree, parent_workspace_id) VALUES ('wt', 'openidea-fix', 1, 'wa')`,
		`INSERT INTO workspaces (id, name, is_session) VALUES ('ws', 'session', 1)`,
		`INSERT INTO chat_threads (id, workspace_id) VALUES ('ta', 'wa'), ('tb', 'wb'), ('tw', 'wt'), ('ts', 'ws'), ('td', 'default'), ('tn', NULL)`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	e.settings(t, `{"memory":{"maxRetrievedMemories":3,"similarityThreshold":0,"queryRewriting":false}}`)
	add := func(body string) string {
		return routetest.Obj(t, e.reg, "POST", "/api/memories", body, 201).Val("id").(string)
	}
	// The query "qqqqqqq" is 7 long: the 7-long memory scores 1, the others a little less.
	b := add(`{"content":"bbbbbbb","threadId":"tb"}`)
	a := add(`{"content":"aaaaaa","threadId":"ta"}`)
	c := add(`{"content":"cccccccc"}`)
	order := func(thread string) (string, string) {
		t.Helper()
		l := e.run(t, `{"message":"qqqqqqq","threadId":"`+thread+`"}`)
		if len(l) != 3 || strings.Count(l[1], `"id":"`) != 3 {
			t.Fatalf("%s: %v", thread, l)
		}
		got := []byte("abc")
		pos := func(ch byte) int {
			return strings.Index(l[1], `"id":"`+map[byte]string{'a': a, 'b': b, 'c': c}[ch]+`"`)
		}
		slices.SortFunc(got, func(x, y byte) int { return pos(x) - pos(y) })
		return string(got), l[2]
	}

	got, ctx := order("ta")
	if got != "acb" {
		t.Fatalf("in openidea: order %s", got)
	}
	for _, s := range []string{
		`1. aaaaaa (this project) [Memory saved-at`,
		`2. cccccccc [Memory saved-at`,
		`3. bbbbbbb (from another project: intellij) [Memory saved-at`,
		`This conversation is in the project \"openidea\".`,
		`never apply it to this project`,
	} {
		if !strings.Contains(ctx, s) {
			t.Fatalf("in openidea, the context lacks %q:\n%s", s, ctx)
		}
	}
	// A worktree is its parent's project.
	if got, ctx := order("tw"); got != "acb" || !strings.Contains(ctx, `aaaaaa (this project)`) {
		t.Fatalf("in the worktree: %s\n%s", got, ctx)
	}
	// No project, the default workspace, a per-chat session: ranked by
	// similarity alone, nothing labelled.
	for _, th := range []string{"tn", "td", "ts"} {
		got, ctx := order(th)
		if got[0] != 'b' || strings.Contains(ctx, "(this project)") ||
			strings.Contains(ctx, "from another project") || strings.Contains(ctx, "This conversation is in the project") {
			t.Fatalf("%s: %s\n%s", th, got, ctx)
		}
	}

	// `alma memory search` in a turn ranks by its thread's project; a
	// project id or name keeps to that project.
	res := func(body string) []any {
		return routetest.Obj(t, e.reg, "POST", "/api/memories/search", body, 200).Val("results").([]any)
	}
	r := res(`{"query":"qqqqqqq","threshold":0,"rewriteQuery":false,"contextThreadId":"ta"}`)
	if len(r) != 3 || r[0].(*jsonx.Object).Val("id") != a || r[2].(*jsonx.Object).Val("id") != b {
		t.Fatalf("search in openidea: %v", r)
	}
	if s, _ := r[0].(*jsonx.Object).Val("score").(float64); s >= 1 || s <= 0.9 {
		t.Fatalf("score is the similarity, not the rank: %v", s)
	}
	for _, p := range []string{"wb", "intellij", "IntelliJ"} {
		r = res(`{"query":"qqqqqqq","threshold":0,"rewriteQuery":false,"projectId":"` + p + `"}`)
		if len(r) != 1 || r[0].(*jsonx.Object).Val("id") != b {
			t.Fatalf("--project %s: %v", p, r)
		}
	}
	// A worktree's id stands for its parent's project.
	r = res(`{"query":"qqqqqqq","threshold":0,"rewriteQuery":false,"projectId":"wt"}`)
	if len(r) != 1 || r[0].(*jsonx.Object).Val("id") != a {
		t.Fatalf("--project of a worktree: %v", r)
	}
}
