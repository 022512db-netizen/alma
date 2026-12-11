package teamhost

// G286: the first steps of hosting that used to start Node at once, done
// in Go while Node is idle (syncTeamHostFromSettings): TeamCore.startHost's
// 'general' channel when the team has none, and the relay code
// persistTeamHostSettings stores when the relay is on and none is stored.

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"

	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// EnsureGeneral is startHost's `if (svc.listChannels().length === 0)
// this.createChannel('general')`: the thread (createThread, then its
// teamChannel flag with skipUpdatedAt), its team_channels row and the
// channel.create audit row, in one transaction. created is the new
// thread's id, "" when the team has a channel already. Nobody is connected
// to an idle host yet, so team_channels_changed reaches no one; Node's
// createChannel broadcasts nothing to the organizer's own windows either.
func EnsureGeneral(ctx context.Context, db *sql.DB) (created string, err error) {
	err = threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM team_channels`).Scan(&n); err != nil || n > 0 {
			return err
		}
		id, err := createChannelTx(ctx, tx, "general", nil)
		created = id
		return err
	})
	if err != nil {
		created = ""
	}
	return created, err
}

// createChannelTx is TeamCore.createChannel's writes for a title already
// cut: createThread, the teamChannel flag (skipUpdatedAt) and
// registerChannel (the row and its channel.create audit row).
func createChannelTx(ctx context.Context, tx *sql.Tx, title string, workspaceID any) (string, error) {
	id, err := chanops.CreateThreadTx(ctx, tx, title, nil, workspaceID, nil)
	if err != nil {
		return "", err
	}
	meta := jsonx.NewObject()
	meta.Set("teamChannel", true)
	upd := jsonx.NewObject()
	upd.Set("metadata", meta)
	if _, err := threadshttp.UpdateThread(tx, id, upd, true); err != nil {
		return "", err
	}
	if err := registerChannelTx(ctx, tx, id, title, "channel"); err != nil {
		return "", err
	}
	return id, nil
}

// registerChannelTx is service.ts registerChannel (its audit row too).
func registerChannelTx(ctx context.Context, tx *sql.Tx, threadID, name, kind string) error {
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO team_channels (thread_id, name, kind, created_at) VALUES (?, ?, ?, ?)`,
		threadID, name, kind, nowISO()); err != nil {
		return err
	}
	action := "channel.create"
	if kind == "thread" {
		action = "thread.share"
	}
	detail := jsonx.NewObject()
	detail.Set("threadId", threadID)
	detail.Set("name", name)
	return auditTx(ctx, tx, action, detail)
}

// auditTx is audit(ORGANIZER_ID, …) inside a write's transaction.
func auditTx(ctx context.Context, tx *sql.Tx, action string, detail *jsonx.Object) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO team_audit (ts, actor, action, detail) VALUES (?, ?, ?, ?)`,
		nowISO(), "organizer", action, jsonx.MarshalString(detail))
	return err
}

// NewRelayCode is generateConnectCode: 32 random bytes, base64url.
func NewRelayCode() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// PersistHost is persistTeamHostSettings(patch) inside a settings write
// (fn of settings.Service.Mutate): settings.team.host becomes
// readTeamHostSettings() without its avatar, then the stored host, then
// the patch, in that key order. false when readTeamHostSettings would
// not read as Go reads it (nothing is changed then).
func PersistHost(st *jsonx.Object, patch *jsonx.Object) bool {
	base, ok := HostSettings(st)
	if !ok {
		return false
	}
	base.Delete("avatar")
	// Anything but an object or nothing under team or host spreads in JS
	// in ways not reproduced: Node does it.
	team, ok := jsonx.AsObject(field(st, "team"))
	if !ok {
		if st.Val("team") != nil {
			return false
		}
		team = jsonx.NewObject()
	}
	if h, ok := jsonx.AsObject(team.Val("host")); ok {
		for _, k := range h.Keys() {
			base.Set(k, h.Val(k))
		}
	} else if team.Val("host") != nil {
		return false
	}
	for _, k := range patch.Keys() {
		base.Set(k, patch.Val(k))
	}
	team.Set("host", base)
	st.Set("team", team)
	return true
}
