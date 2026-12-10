package teamhost

// G242: the organizer's lists (svc.listMembers, svc.listInvites) read from
// the team tables, for GET /api/team/host/members and /host/invites while
// Node is idle. A value Node would hand on as something other than a
// string or null (a BLOB, a number) leaves the read to Node (ok false).

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ListMembers is listMembers(): every team_members row, oldest invite
// first, as rowToMember.
func ListMembers(ctx context.Context, db *sql.DB) ([]any, bool) {
	rows, err := db.QueryContext(ctx, `SELECT `+memberCols+` FROM team_members ORDER BY invited_at ASC`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	list := []any{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, false
		}
		list = append(list, m)
	}
	return list, rows.Err() == nil
}

// inviteKeys are listInvites' fields, in the columns' order.
var inviteKeys = [...]string{"id", "name", "createdAt", "expiresAt", "usedBy", "usedAt"}

// ListInvites is listInvites(): every team_invites row, newest first.
func ListInvites(ctx context.Context, db *sql.DB) ([]any, bool) {
	rows, err := db.QueryContext(ctx, `SELECT code_hash, name, created_at, expires_at, used_by, used_at FROM team_invites ORDER BY created_at DESC`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	list := []any{}
	for rows.Next() {
		var v [len(inviteKeys)]any
		ptrs := make([]any, len(v))
		for i := range v {
			ptrs[i] = &v[i]
		}
		if rows.Scan(ptrs...) != nil {
			return nil, false
		}
		o := jsonx.NewObject()
		for i, k := range inviteKeys {
			switch x := v[i].(type) {
			case nil:
				o.Set(k, nil)
			case string:
				o.Set(k, jsonx.DecodeUTF8([]byte(x)))
			default:
				return nil, false
			}
		}
		list = append(list, o)
	}
	return list, rows.Err() == nil
}
