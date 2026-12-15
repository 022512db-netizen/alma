package refs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestSearchSubagents(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	proj := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(filepath.Join(proj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, ".claude", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".claude", "agents", "sec.md"),
		[]byte("---\nname: sec-auditor\ndescription: Audits auth and secrets\n---\nCheck everything.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, g, db := testService(t)
	if _, err := db.Exec(`CREATE TABLE workspaces (id TEXT PRIMARY KEY, path TEXT NOT NULL, name TEXT NOT NULL, remote_host_id TEXT, is_worktree INTEGER DEFAULT 0, show_in_list INTEGER DEFAULT 1, archived_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces (id, path, name, created_at, updated_at) VALUES ('w1', ?, 'Proj', 'a', 'a')`, proj); err != nil {
		t.Fatal(err)
	}
	raw, _ := jsonx.Parse([]byte(`{"enabled":true,"subagents":true,"profiles":[{"id":"developer","name":"Developer","executionMode":"coder","enabled":true,"color":"#2f8f74","summary":"Implements code","focus":["coding"]}]}`))
	s.AgentsSettings = func(context.Context) (*jsonx.Object, error) { return raw.(*jsonx.Object), nil }

	// Browse kinds=agent: managed profile, project file subagent, then built-in subagent types.
	code, body, err := call(t, g, "GET", "/api/refs/search?kinds=agent&workspaceId=w1", "")
	if err != nil || code != 200 {
		t.Fatalf("browse: %d %s %v", code, body, err)
	}
	for _, want := range []string{
		`"uri":"alma://agent/developer"`,
		`"uri":"alma://agent/sec-auditor"`,
		`"uri":"alma://agent/Explore"`,
		`"uri":"alma://agent/Plan"`,
		`"uri":"alma://agent/general-purpose"`,
		`"uri":"alma://agent/coder"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("browse missing %s in %s", want, body)
		}
	}

	// Bare @subagent returns all subagents.
	code, body, err = call(t, g, "GET", "/api/refs/search?kinds=agent&workspaceId=w1&q=subagent", "")
	if err != nil || code != 200 || !strings.Contains(body, `"id":"Explore"`) || !strings.Contains(body, `"id":"sec-auditor"`) || !strings.Contains(body, `"id":"developer"`) {
		t.Fatalf("q=subagent: %d %s %v", code, body, err)
	}

	// Claude-style @agent-Explore matches Explore directly.
	code, body, err = call(t, g, "GET", "/api/refs/search?kinds=agent&workspaceId=w1&q=agent-Explore", "")
	if err != nil || code != 200 || !strings.Contains(body, `"id":"Explore"`) {
		t.Fatalf("q=agent-Explore: %d %s %v", code, body, err)
	}

	// Ordinary English words like "subject" must not match subagents.
	code, body, err = call(t, g, "GET", "/api/refs/search?kinds=agent&workspaceId=w1&q=subject", "")
	if err != nil || code != 200 || body != `{"query":"subject","results":[]}` {
		t.Fatalf("q=subject should return empty: %d %s %v", code, body, err)
	}
}
