package workspaces

import "context"

// RemoveWorktree (G336) is gitService.deleteWorktree(parentPath,
// worktreePath, false) for the worktree cleanup sweep
// (threadshttp.SweepWorktrees): git worktree remove without --force, run
// in the parent, then git worktree prune. git refuses a worktree with
// uncommitted or untracked changes, which the sweep then keeps.
func RemoveWorktree(_ context.Context, parentPath, worktreePath string) error {
	if err := optionLike(worktreePath); err != nil {
		return err
	}
	return (&git{cwd: parentPath}).deleteWorktree(worktreePath, false)
}
