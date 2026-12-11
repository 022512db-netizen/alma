package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

// G292: the Windows shell fact from the stored preference and the Node
// child's env (Path read as PATH), with fake files only.
func TestG292WinShellFact(t *testing.T) {
	t.Setenv("ALMA_NODE_WIN_SHELL", "")
	path := filepath.Join(t.TempDir(), "chat_threads.db")
	if _, err := schema.Migrate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	gitDir := filepath.Join("D:", "Git")
	bash := filepath.Join(gitDir, "bin", "bash.exe")
	pwshDir := filepath.Join("F:", "pwsh")
	pwsh := filepath.Join(pwshDir, "pwsh.exe")
	files := map[string]bool{filepath.Join(gitDir, "cmd", "git.exe"): true, bash: true, pwsh: true}
	exists := func(p string) bool { return files[p] }
	s := &Server{nodeEnv: []string{"PATH=nowhere", "Path=" + filepath.Join(gitDir, "cmd") + string(os.PathListSeparator) + pwshDir}}

	fact := func() (string, string) {
		t.Helper()
		o, why := s.winShellFact(ctx, db, exists)
		if o == nil {
			return "", why
		}
		return jsonx.MarshalString(o), why
	}
	if got, why := fact(); got != `{"type":"bash","path":`+jsonx.MarshalString(bash)+`,"pwsh":false}` {
		t.Fatalf("no row: %s %s", got, why)
	}
	set := func(v string) {
		t.Helper()
		if _, err := db.Exec(`INSERT OR REPLACE INTO app_settings (id, settings_data, created_at, updated_at) VALUES ('default', ?, 'x', 'x')`, v); err != nil {
			t.Fatal(err)
		}
	}
	set(`{"general":{"windowsShell":"powershell"}}`)
	if got, _ := fact(); got != `{"type":"powershell","path":`+jsonx.MarshalString(pwsh)+`,"pwsh":true}` {
		t.Fatalf("powershell: %s", got)
	}
	set(`{"general":"x"}`)
	if got, _ := fact(); got != `{"type":"bash","path":`+jsonx.MarshalString(bash)+`,"pwsh":false}` {
		t.Fatalf("odd general: %s", got)
	}
	set(`{bad`)
	if got, why := fact(); got != "" || why == "" {
		t.Fatalf("bad JSON: %s %q", got, why)
	}
	set(`{}`)
	t.Setenv("ALMA_NODE_WIN_SHELL", "1")
	if got, why := fact(); got != "" || why == "" {
		t.Fatalf("kill switch: %s %q", got, why)
	}
	if v := (&Server{nodeEnv: []string{"path=a", "Other=b"}}).nodeGetenvFold("PATH"); v != "a" {
		t.Fatalf("fold: %q", v)
	}
}
