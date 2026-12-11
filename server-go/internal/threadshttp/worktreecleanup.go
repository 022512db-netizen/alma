package threadshttp

// G336: auto-clean worktrees (general.autoCleanupWorktrees, Off by default):
// electron/worktree-auto-cleanup.ts, run here so the sweep goes on while
// Node is parked. Node runs it when the Go server is not in front
// (ALMA_GO_WORKTREE_CLEANUP=1 keeps Node's idle); ALMA_NODE_WORKTREE_CLEANUP=1
// leaves it to Node.
//
// A worktree whose chats are all archived or deleted has its folder removed
// with git worktree remove without --force (git refuses one with
// uncommitted or untracked changes, so it stays; ignored build output goes
// with the folder), the branch kept. Its chats move to the parent project
// and the row goes, broadcast as workspace_deleted.
//
// Left alone: remote worktrees, one with a chat that is not archived or is
// generating, and one made or used within the last hour.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// WorktreeCleanupEnv tells Node that Go runs the sweep.
const WorktreeCleanupEnv = "ALMA_GO_WORKTREE_CLEANUP"

// WorktreeCleanupInGo: G336 is on.
func WorktreeCleanupInGo() bool { return os.Getenv("ALMA_NODE_WORKTREE_CLEANUP") != "1" }

// WorktreeCleanupInterval is WORKTREE_CLEANUP_INTERVAL_MS.
const WorktreeCleanupInterval = 15 * time.Minute

// WorktreeCleanupFirst is FIRST_PASS_MS.
var WorktreeCleanupFirst = time.Minute

const worktreeQuiet = time.Hour

// AutoCleanupWorktrees is autoCleanupWorktrees: general.autoCleanupWorktrees
// is true.
func AutoCleanupWorktrees(settings *jsonx.Object) bool {
	if settings == nil {
		return false
	}
	general, ok := jsonx.AsObject(settings.Val("general"))
	if !ok {
		return false
	}
	return general.Val("autoCleanupWorktrees") == true
}

const worktreeCandidatesSQL = `SELECT w.id, w.path, w.parent_workspace_id, p.path AS parent_path, w.created_at
  FROM workspaces w
  LEFT JOIN workspaces p ON p.id = w.parent_workspace_id
 WHERE w.is_worktree = 1 AND w.parent_workspace_id IS NOT NULL AND w.remote_host_id IS NULL AND w.is_temporary = 0`

const worktreeThreadsSQL = `SELECT id, metadata, is_generating, updated_at FROM chat_threads WHERE workspace_id = ?`

type wtCandidate struct {
	id, path, parentID, parentPath, createdAt string
}

type wtThread struct {
	id, metadata, updatedAt string
	generating              bool
}

func nullStr(v sql.NullString) string {
	if v.Valid {
		return v.String
	}
	return ""
}

func worktreeCandidates(ctx context.Context, db *sql.DB) ([]wtCandidate, error) {
	rows, err := db.QueryContext(ctx, worktreeCandidatesSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []wtCandidate
	for rows.Next() {
		var id, path, parent, parentPath, created sql.NullString
		if err := rows.Scan(&id, &path, &parent, &parentPath, &created); err != nil {
			return nil, err
		}
		out = append(out, wtCandidate{nullStr(id), nullStr(path), nullStr(parent), nullStr(parentPath), nullStr(created)})
	}
	return out, rows.Err()
}

func worktreeThreads(ctx context.Context, db *sql.DB, id string) ([]wtThread, error) {
	rows, err := db.QueryContext(ctx, worktreeThreadsSQL, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []wtThread
	for rows.Next() {
		var tid, meta, updated sql.NullString
		var gen sql.NullInt64
		if err := rows.Scan(&tid, &meta, &gen, &updated); err != nil {
			return nil, err
		}
		out = append(out, wtThread{id: nullStr(tid), metadata: nullStr(meta), updatedAt: nullStr(updated), generating: gen.Valid && gen.Int64 != 0})
	}
	return out, rows.Err()
}

// wtArchived is isArchived: metadata.gtdStatus is "archived".
func wtArchived(metadata string) bool {
	if metadata == "" {
		return false
	}
	var m map[string]any
	if json.Unmarshal([]byte(metadata), &m) != nil || m == nil {
		return false
	}
	return m["gtdStatus"] == "archived"
}

// wtRecent is recent: iso is within the last hour (an unreadable time is
// not).
func wtRecent(iso string, now time.Time) bool {
	if iso == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		return false
	}
	return now.Sub(t) < worktreeQuiet
}

// worktreeDone is worktreeDone: whether the sweep may remove ws's folder.
func worktreeDone(ws wtCandidate, threads []wtThread, now time.Time, busy func(string) bool) bool {
	if ws.parentPath == "" || ws.path == "" {
		return false
	}
	if wtRecent(ws.createdAt, now) {
		return false
	}
	for _, th := range threads {
		if !wtArchived(th.metadata) {
			return false
		}
		if th.generating || (busy != nil && busy(th.id)) {
			return false
		}
		if wtRecent(th.updatedAt, now) {
			return false
		}
	}
	return true
}

func wtExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// retireWorktree is the store's retire: the chats go to the parent
// project, then deleteWorkspace's transaction (artifact links detached,
// the row deleted). Whether a row went.
func retireWorktree(ctx context.Context, db *sql.DB, id, parentID string) (bool, error) {
	gone := false
	err := writeTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE chat_threads SET workspace_id = ? WHERE workspace_id = ?`, parentID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE chat_threads SET artifact_workspace_id = NULL WHERE artifact_workspace_id = ?`, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM workspaces WHERE id = ?`, id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		gone = n > 0
		return nil
	})
	return gone, err
}

// SweepWorktrees is sweepWorktrees: one pass, the ids of the worktrees
// whose folders went.
func (s *Service) SweepWorktrees(ctx context.Context, now time.Time) ([]string, error) {
	if s.RemoveWorktree == nil {
		return nil, nil
	}
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	cands, err := worktreeCandidates(ctx, db)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, ws := range cands {
		threads, err := worktreeThreads(ctx, db, ws.id)
		if err != nil {
			return removed, err
		}
		if !worktreeDone(ws, threads, now, s.Busy) {
			continue
		}
		if !wtExists(ws.parentPath) {
			continue
		}
		if wtExists(ws.path) {
			if err := s.RemoveWorktree(ctx, ws.parentPath, ws.path); err != nil {
				// Uncommitted or untracked changes, a lock, a submodule:
				// git said no; keep it.
				msg, _, _ := strings.Cut(err.Error(), "\n")
				log.Printf("[WorktreeCleanup] kept %s: %s", ws.path, msg)
				continue
			}
		}
		// Gone by hand or by the remove above: the row goes too, the
		// threads checked again (a chat may have been revived meanwhile).
		threads, err = worktreeThreads(ctx, db, ws.id)
		if err != nil {
			return removed, err
		}
		if !worktreeDone(ws, threads, now, s.Busy) {
			continue
		}
		gone, err := retireWorktree(ctx, db, ws.id, ws.parentID)
		if err != nil {
			return removed, err
		}
		if !gone {
			continue
		}
		removed = append(removed, ws.id)
		if s.ThreadSync != nil {
			if err := s.ThreadSync(ctx, "workspace_deleted", map[string]any{"id": ws.id}); err != nil {
				log.Printf("[WorktreeCleanup] broadcast %s: %v", ws.id, err)
			}
		}
	}
	return removed, nil
}

func (s *Service) wtcKick() chan struct{} {
	s.wtc.once.Do(func() { s.wtc.kick = make(chan struct{}, 1) })
	return s.wtc.kick
}

// KickWorktreeCleanup runs a pass now (the setting turned on).
func (s *Service) KickWorktreeCleanup() {
	select {
	case s.wtcKick() <- struct{}{}:
	default:
	}
}

// RunWorktreeCleanup is WorktreeAutoCleaner.start: once Go is ready, a pass
// a minute later, then every 15 minutes and on each kick, while enabled()
// says the setting is on.
func (s *Service) RunWorktreeCleanup(ctx context.Context, ready func(context.Context) error, enabled func(context.Context) bool) {
	if ready != nil && ready(ctx) != nil {
		return
	}
	kick := s.wtcKick()
	pass := func() {
		if !enabled(ctx) {
			return
		}
		ids, err := s.SweepWorktrees(ctx, time.Now())
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("[WorktreeCleanup] sweep failed: %v", err)
		}
		if len(ids) > 0 {
			log.Printf("[WorktreeCleanup] removed %d finished worktree(s)", len(ids))
		}
	}
	first := time.NewTimer(WorktreeCleanupFirst)
	defer first.Stop()
	t := time.NewTicker(WorktreeCleanupInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
			pass()
		case <-t.C:
			pass()
		case <-kick:
			pass()
		}
	}
}
