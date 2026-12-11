package teamhost

// G289: the organizer's policy and revoke ops (writeTeamForGo) in Go
// while Go hosts the team with Node idle, as orgwrites.go's are.

import (
	"context"
	"database/sql"
	"errors"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// SetPolicy is service.ts setPolicy(patch), the patch the PUT route built
// (team.policyPatch: mode a known string, topics strings, rate an object
// or an array): merged over the stored policy, normalized, stored, its
// policy.update audit row written; the policy with its new updatedAt.
func SetPolicy(ctx context.Context, db *sql.DB, patch *jsonx.Object) (*jsonx.Object, error) {
	var out *jsonx.Object
	err := orgWrite(ctx, db, func(tx *sql.Tx) error {
		cur, err := policyRow(ctx, tx)
		if err != nil {
			return err
		}
		merged := jsonx.NewObject()
		// patch.mode ?? current.mode, patch.topics ?? current.topics: the
		// route sends no null.
		for _, k := range []string{"mode", "topics"} {
			v, has := patch.Get(k)
			if !has || v == nil {
				v = cur.Val(k)
			}
			merged.Set(k, v)
		}
		// { ...current.rate, ...(patch.rate ?? {}) }: an array spreads its
		// indices, which normalizeRate never reads.
		rate := jsonx.NewObject()
		cr, _ := jsonx.AsObject(cur.Val("rate"))
		for _, k := range cr.Keys() {
			rate.Set(k, cr.Val(k))
		}
		if pr, ok := jsonx.AsObject(patch.Val("rate")); ok {
			for _, k := range pr.Keys() {
				rate.Set(k, pr.Val(k))
			}
		} else if v := patch.Val("rate"); v != nil {
			if _, isArr := v.([]any); !isArr {
				return errDefer
			}
		}
		merged.Set("rate", rate)
		norm, err := normalizePolicy(merged, nil)
		if err != nil {
			return err
		}
		data := jsonx.NewObject()
		for _, k := range []string{"mode", "topics", "rate"} {
			data.Set(k, norm.Val(k))
		}
		ts := nowISO()
		if _, err := tx.ExecContext(ctx, `INSERT INTO team_policy (id, data, updated_at) VALUES (1, ?, ?)
             ON CONFLICT(id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, jsonx.MarshalString(data), ts); err != nil {
			return err
		}
		topics, _ := norm.Val("topics").([]any)
		detail := jsonx.NewObject()
		detail.Set("mode", norm.Val("mode"))
		detail.Set("topics", float64(len(topics)))
		detail.Set("rate", norm.Val("rate"))
		if err := auditTx(ctx, tx, "policy.update", detail); err != nil {
			return err
		}
		norm.Set("updatedAt", ts)
		out = norm
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeMember is service.ts revokeMember(id): an active member revoked
// (its token gone), the member.revoke audit row (written for any id, as
// Node writes it), and the member as getMember reads it; 404 "No such
// member" (the op's throw) when there is none.
func RevokeMember(ctx context.Context, db *sql.DB, id string) (*jsonx.Object, error) {
	var member *jsonx.Object
	err := orgWrite(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE team_members SET status = 'revoked', revoked_at = ?, token_hash = NULL WHERE id = ? AND status = 'active'`,
			nowISO(), id); err != nil {
			return err
		}
		d := jsonx.NewObject()
		d.Set("id", id)
		if err := auditTx(ctx, tx, "member.revoke", d); err != nil {
			return err
		}
		m, err := scanMember(tx.QueryRowContext(ctx, `SELECT `+memberCols+` FROM team_members WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return &OrgError{Status: 404, Message: "No such member"}
		}
		if err != nil {
			return err
		}
		member = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return member, nil
}

// OrgFanOut is TeamCore.fanOut(typ, data) while Go hosts with Node idle:
// the members connected to the idle listener and the organizer's own
// /ws/team sockets (Local).
func (rt *Runtime) OrgFanOut(ctx context.Context, typ string, data any) {
	l := rt.listener()
	if l == nil || l.backendAddr() != "" {
		return
	}
	rt.fanOut(ctx, l, typ, data)
}

// MembersChanged is TeamCore.membersChanged while Go hosts with Node
// idle; false when the view is not one Go reads (nothing sent).
func (rt *Runtime) MembersChanged(ctx context.Context) bool {
	l := rt.listener()
	if l == nil || l.backendAddr() != "" {
		return false
	}
	view, err := rt.membersView(ctx, l.memberIDs())
	if err != nil {
		return false
	}
	rt.fanOut(ctx, l, "team_members_changed", view)
	return true
}

// Disconnect is host.disconnectMember(id) on the idle listener.
func (rt *Runtime) Disconnect(id string) {
	if l := rt.listener(); l != nil && l.backendAddr() == "" {
		l.disconnect(id)
	}
}
