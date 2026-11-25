package workspaces

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// TestDefaultWorkspaceInGo: a fresh database's default workspace is made in
// Go (a lazy Node never ran initializeDefaultWorkspace); the kill switch
// leaves it to Node (nil: the route defers).
func TestDefaultWorkspaceInGo(t *testing.T) {
	ctx := context.Background()
	db := turnProjectDB(t)
	s := &Service{DataDir: t.TempDir()}
	t.Setenv("ALMA_NODE_GEN_DEFAULT_WS", "1")
	if ws, err := s.defaultWorkspace(ctx, db); err != nil || ws != nil {
		t.Fatalf("kill switch: %v %v", ws, err)
	}
	t.Setenv("ALMA_NODE_GEN_DEFAULT_WS", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "1")
	if ws, err := s.defaultWorkspace(ctx, db); err != nil || ws != nil {
		t.Fatalf("OWNER: %v %v", ws, err)
	}
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	ws, err := s.defaultWorkspace(ctx, db)
	if err != nil || ws == nil {
		t.Fatalf("%v %v", ws, err)
	}
	if ws.Path() != filepath.Join(s.DataDir, "workspaces", "default") || ws.IsTemporary() || ws.str("name") != "Default" {
		t.Fatalf("row: %s temp=%v", ws.Path(), ws.IsTemporary())
	}
	again, err := s.defaultWorkspace(ctx, db)
	if err != nil || again == nil || again.ID() != ws.ID() {
		t.Fatalf("second: %v %v", again, err)
	}
}

// TestListFreshDBHasDefault: on a fresh database (a lazy Node never ran
// initializeDefaultWorkspace) the first GET /api/workspaces already lists
// the default row, flagged isDefault, as Node's list does after startup.
func TestListFreshDBHasDefault(t *testing.T) {
	db := turnProjectDB(t)
	s := &Service{DataDir: t.TempDir(), DB: func() *sql.DB { return db }}
	w := httptest.NewRecorder()
	if err := s.list(w, httptest.NewRequest("GET", "/api/workspaces", nil), nil, false); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err, w.Body.String())
	}
	if len(got) != 1 || got[0]["isDefault"] != true || got[0]["name"] != "Default" {
		t.Fatalf("first list: %s", w.Body.String())
	}
}
