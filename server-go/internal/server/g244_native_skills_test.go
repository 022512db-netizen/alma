package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/skills"
)

// TestG244NativeSkillsTurnWorkspace: goNativeSkillsConfig's list is the
// turn's workspace's skills (its project skills first), even when a turn of
// another workspace loaded the cache last.
func TestG244NativeSkillsTurnWorkspace(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	ctx := context.Background()
	db := routetest.DB(t, crystalReadsSchema)
	mustExec(t, db, `CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT NOT NULL)`)
	mustExec(t, db, `CREATE TABLE skills (id TEXT PRIMARY KEY, path TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1, sort_order INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL)`)
	home, bundled, ws := t.TempDir(), t.TempDir(), t.TempDir()
	skill := func(dir, name string) {
		os.MkdirAll(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: d\n---\nbody\n"), 0o644)
	}
	skill(filepath.Join(home, ".agents", "skills"), "actionbook")
	skill(filepath.Join(ws, ".alma", "skills"), "test-skill")
	s := &Server{db: db}
	s.Skills = &skills.Service{DB: s.DB, Bridge: g143Skills{bundled}, Home: func() (string, error) { return home, nil }}
	names := func(l []*jsonx.Object) (out []string) {
		for _, sk := range l {
			out = append(out, sk.Val("name").(string))
		}
		return out
	}
	// Another workspace's turn (none) loaded the cache last.
	if _, err := s.Skills.TurnSkills(ctx, ""); err != nil {
		t.Fatal(err)
	}
	req := jsonx.NewObject()
	req.Set("workspacePath", ws)
	got, err := s.turnNativeSkillList(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if n := names(got); len(n) != 2 || n[0] != "test-skill" || n[1] != "actionbook" {
		t.Fatalf("turn's workspace: %v", n)
	}
	// The names the turn reads come from the same load.
	if name := s.turnSkillNames(ctx); name(got[0].Val("id").(string)) != "test-skill" {
		t.Fatal("project skill's name not found")
	}
	// Kill switch: the cache as it was.
	if _, err := s.Skills.TurnSkills(ctx, ""); err != nil {
		t.Fatal(err)
	}
	s.nodeEnv = []string{"ALMA_NODE_NATIVE_SKILLS_CACHE=1"}
	got, err = s.turnNativeSkillList(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if n := names(got); len(n) != 1 || n[0] != "actionbook" {
		t.Fatalf("kill switch: %v", n)
	}
}
