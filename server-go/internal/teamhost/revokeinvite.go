package teamhost

import (
	"context"
	"database/sql"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/team"
)

// RevokeInviteEnv set to 1 leaves DELETE /api/team/host/invites/:id's
// invite-revoke op to Node.
const RevokeInviteEnv = "ALMA_NODE_TEAM_INVITE_REVOKE"

// RevokeInvite is service.ts revokeInvite: an open invite (one nobody has
// used) leaves team_invites, with its invite.revoke audit row. ok=false
// (nothing written) for an id whose cut JS would make differently, or a
// table Go cannot write: Node's op answers then.
func RevokeInvite(ctx context.Context, db *sql.DB, id string) (revoked, ok bool) {
	if os.Getenv(RevokeInviteEnv) == "1" || db == nil {
		return false, false
	}
	short, sure := team.JSSlice(id, 12)
	if !sure {
		return false, false
	}
	r, err := db.ExecContext(ctx, `DELETE FROM team_invites WHERE code_hash = ? AND used_by IS NULL`, id)
	if err != nil {
		return false, false
	}
	n, err := r.RowsAffected()
	if err != nil {
		return false, false
	}
	if n > 0 {
		d := jsonx.NewObject()
		d.Set("id", short)
		audit(ctx, db, "organizer", "invite.revoke", d)
	}
	return n > 0, true
}
