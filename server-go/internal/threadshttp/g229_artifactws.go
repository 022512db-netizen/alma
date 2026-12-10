package threadshttp

// G229: databaseService.createArtifactWorkspace in Go. A chat created with
// artifacts on, artifacts turned on for a chat without a workspace, and
// getThread's stale artifact workspace repair each made one, and each woke
// an idle Node to do it.

import (
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// artifactDir is the userData folder the artifact workspaces go under, or
// "" when they are Node's (no DataDir, or the kill switch
// ALMA_NODE_ARTIFACT_WORKSPACE=1).
func (s *Service) artifactDir() string {
	if os.Getenv("ALMA_NODE_ARTIFACT_WORKSPACE") == "1" {
		return ""
	}
	return s.DataDir
}

// createArtifactWorkspace is createArtifactWorkspace(name) inside tx:
// userData/artifacts/<id> made on disk and a workspaces row hidden from
// the list. dataDir "" defers.
func createArtifactWorkspace(tx dbtx, dataDir, name string) (string, error) {
	if dataDir == "" {
		return "", errDefer
	}
	id := dbrow.NewID()
	dir := filepath.Join(dataDir, "artifacts", id)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", err
	}
	now := dbrow.Now()
	if _, err := tx.Exec(`INSERT INTO "workspaces" ("id", "path", "name", "is_temporary", "show_in_list", "created_at", "updated_at") VALUES (?, ?, ?, 0, 0, ?, ?)`,
		id, dir, name, now, now); err != nil {
		return "", err
	}
	return id, nil
}

// staleArtifact: the thread has artifacts on and an artifact workspace
// that no longer exists, which getThread replaces.
type staleArtifact struct {
	deferReason
	id, title, ws string
}

func (e *staleArtifact) Unwrap() error { return errDefer }

// repairedRead is getThread's read with the stale artifact workspace
// repair: a new workspace named for the thread, stored with skipUpdatedAt,
// and the thread read again. dataDir "" leaves the repair to Node.
func repairedRead(tx dbtx, dataDir string, read func() (*jsonx.Object, error)) (*jsonx.Object, error) {
	t, err := read()
	var sa *staleArtifact
	if !errors.As(err, &sa) || dataDir == "" {
		return t, err
	}
	log.Printf("[getThread] Stale artifact workspace %s, creating new one", sa.ws)
	ws, err := createArtifactWorkspace(tx, dataDir, "Artifacts - "+sa.title)
	if err != nil {
		return nil, err
	}
	u := jsonx.NewObject()
	u.Set("artifactWorkspaceId", ws)
	if row, err := updateRow(tx, sa.id, u, true); err != nil || row == nil {
		if err == nil {
			err = deferWhy("thread gone during the artifact repair")
		}
		return nil, err
	}
	return read()
}
