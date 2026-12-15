package turnrefs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestResolveAgentCards(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	proj := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(filepath.Join(proj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".alma", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	agentPath := filepath.Join(proj, ".alma", "agents", "auditor.md")
	if err := os.WriteFile(agentPath, []byte("---\nname: sec-auditor\ndescription: Audits auth\n---\nCheck every token.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	db := routetest.DB(t, schema)
	for _, q := range []string{
		`INSERT INTO workspaces (id, path, name) VALUES ('w1', '` + filepath.ToSlash(proj) + `', 'Proj')`,
		`INSERT INTO chat_threads (id, title, workspace_id, created_at, updated_at) VALUES ('t1', 'T1', 'w1', '` + ts + `', '` + ts + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	raw, _ := jsonx.Parse([]byte(`{"enabled":true,"subagents":true,"profiles":[{"id":"developer","name":"Developer","executionMode":"coder","enabled":true,"summary":"Implements features","prompt":"Write clean code.","focus":["coding"],"delegatesTo":["researcher"]}]}`))
	agents := func(context.Context) (*jsonx.Object, error) { return raw.(*jsonx.Object), nil }

	msgs, _ := jsonx.Parse([]byte(`[{"role":"user","parts":[{"type":"text","text":"Use @[Developer](alma://agent/developer), @[Explore](alma://agent/Explore) and @[sec-auditor](alma://agent/sec-auditor)"}]}]`))
	got, err := BuildWith(context.Background(), db, "t1", msgs.([]any), agents)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`- @Developer → alma://agent/developer [agent]`,
		`Task(agent_id: "developer", description: "...", prompt: "...")`,
		`- @Explore → alma://agent/Explore [agent]`,
		`built-in subagent`,
		`Task(subagent_type: "Explore", description: "...", prompt: "...")`,
		`- @sec-auditor → alma://agent/sec-auditor [agent]`,
		`custom subagent · project`,
		`Task(agent_id: "sec-auditor", description: "...", prompt: "...")`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("BuildWith missing %q in:\n%s", want, got)
		}
	}

	// ResolveWith full=true returns custom agent prompt body and managed profile prompt.
	obj, found, err := ResolveWith(context.Background(), db, "alma://agent/developer", true, agents)
	if err != nil || !found || obj.Val("body") != "Write clean code." {
		t.Fatalf("ResolveWith developer: found=%v err=%v obj=%s", found, err, jsonx.MarshalString(obj))
	}
	obj, found, err = ResolveWith(context.Background(), db, "alma://agent/Explore", false, agents)
	if err != nil || !found || obj.Val("exists") != true || obj.Val("id") != "Explore" {
		t.Fatalf("ResolveWith Explore: found=%v err=%v obj=%s", found, err, jsonx.MarshalString(obj))
	}
	ctxWithThread := refs.WithResolveThreadID(context.Background(), "t1")
	obj, found, err = ResolveWith(ctxWithThread, db, "alma://agent/sec-auditor", true, agents)
	if err != nil || !found || obj.Val("exists") != true || obj.Val("body") != "Check every token." {
		t.Fatalf("ResolveWith sec-auditor: found=%v err=%v obj=%s", found, err, jsonx.MarshalString(obj))
	}
}
