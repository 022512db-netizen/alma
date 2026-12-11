package teamhost

// G287: the organizer's own channel and invite writes (writeTeamForGo's
// channel, share, unshare, archive and invite ops) while Go hosts with no
// Node behind the listener. Each is TeamCore's or service.ts's function
// in one transaction; the caller fans team_channels_changed out
// (ChannelsChanged) and sends the thread_updated a share or unshare makes
// to the organizer's own windows. ALMA_NODE_TEAM_HOST_ORGWRITES=1 leaves
// them to Node (it wakes).

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/htmlmd"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// OrgWritesEnv is the kill switch.
const OrgWritesEnv = "ALMA_NODE_TEAM_HOST_ORGWRITES"

// OrgWritesOn reports the organizer's writes are Go's while it hosts.
func OrgWritesOn() bool { return os.Getenv(OrgWritesEnv) != "1" }

// OrgError is an error TeamCore throws with a status: the op answers
// {error: {status, message}}.
type OrgError struct {
	Status  int
	Message string
}

func (e *OrgError) Error() string { return e.Message }

// ErrOrgDefer: Go does not write this one as Node would; nothing was
// written, Node must.
var ErrOrgDefer = errors.New("teamhost: the organizer's write is Node's")

func orgWrite(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	if db == nil {
		return ErrOrgDefer
	}
	// WriteTx answers any error as its own defer, so an OrgError is kept
	// aside. Each is thrown before anything is written: the empty
	// transaction commits.
	var oe *OrgError
	err := threadshttp.WriteTx(ctx, db, func(tx *sql.Tx) error {
		err := fn(tx)
		if errors.As(err, &oe) {
			return nil
		}
		return err
	})
	if oe != nil {
		return oe
	}
	if err != nil {
		return ErrOrgDefer
	}
	return nil
}

// CreateChannel is TeamCore.createChannel(name, workspaceId): the
// channel, as getChannel reads it.
func CreateChannel(ctx context.Context, db *sql.DB, name string, workspaceID any) (*jsonx.Object, error) {
	title, ok := htmlmd.UTF16Prefix(jsonx.TrimJS(name), 80)
	if !ok {
		return nil, ErrOrgDefer
	}
	if title == "" {
		title = "general"
	}
	var channel *jsonx.Object
	err := orgWrite(ctx, db, func(tx *sql.Tx) error {
		id, err := createChannelTx(ctx, tx, title, workspaceID)
		if err != nil {
			return err
		}
		channel, err = getChannel(ctx, tx, id)
		if err == nil && channel == nil {
			err = ErrOrgDefer
		}
		return err
	})
	return channel, err
}

// ShareThread is TeamCore.shareThread: the channel, and the thread row
// to broadcast (nil when it was shared already: nothing written).
func ShareThread(ctx context.Context, db *sql.DB, threadID string) (channel, thread *jsonx.Object, err error) {
	err = orgWrite(ctx, db, func(tx *sql.Tx) error {
		existing, err := getChannel(ctx, tx, threadID)
		if err != nil || existing != nil {
			channel = existing
			return err
		}
		row, err := threadshttp.ThreadRow(tx, threadID)
		if err != nil {
			return ErrOrgDefer
		}
		if row == nil {
			return &OrgError{404, "No such thread"}
		}
		if meta, ok := jsonx.AsObject(row.Val("metadata")); ok && jsonx.Truthy(meta.Val("isCron")) {
			return &OrgError{400, "Cron threads cannot be shared"}
		} else if !ok && row.Val("metadata") != nil {
			return ErrOrgDefer // a metadata Node reads its own way
		}
		title, ok := row.Val("title").(string)
		if !ok {
			return ErrOrgDefer
		}
		meta := jsonx.NewObject()
		meta.Set("teamShared", true)
		upd := jsonx.NewObject()
		upd.Set("metadata", meta)
		if thread, err = threadshttp.UpdateThread(tx, threadID, upd, true); err != nil {
			return err
		}
		if err := registerChannelTx(ctx, tx, threadID, title, "thread"); err != nil {
			return err
		}
		channel, err = getChannel(ctx, tx, threadID)
		if err == nil && (channel == nil || thread == nil) {
			err = ErrOrgDefer
		}
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return channel, thread, nil
}

// UnshareThread is TeamCore.unshareThread. changed is false when there was
// no such channel (nothing written, nothing to fan out); thread is the row
// to broadcast, nil when the thread is gone.
func UnshareThread(ctx context.Context, db *sql.DB, threadID string) (changed bool, thread *jsonx.Object, err error) {
	err = orgWrite(ctx, db, func(tx *sql.Tx) error {
		c, err := getChannel(ctx, tx, threadID)
		if err != nil || c == nil {
			return err
		}
		if c.Val("kind") != "thread" {
			return &OrgError{400, "Not a shared thread"}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM team_channels WHERE thread_id = ?`, threadID); err != nil {
			return err
		}
		detail := jsonx.NewObject()
		detail.Set("threadId", threadID)
		if err := auditTx(ctx, tx, "thread.unshare", detail); err != nil {
			return err
		}
		changed = true
		row, err := threadshttp.ThreadRow(tx, threadID)
		if err != nil {
			return ErrOrgDefer
		}
		if row == nil {
			return nil
		}
		meta := jsonx.NewObject()
		meta.Set("teamShared", false)
		upd := jsonx.NewObject()
		upd.Set("metadata", meta)
		thread, err = threadshttp.UpdateThread(tx, threadID, upd, true)
		return err
	})
	if err != nil {
		return false, nil, err
	}
	return changed, thread, nil
}

// SetChannelArchived is TeamCore.setChannelArchived: assertChannel, then
// service.ts setChannelArchived (its audit row too).
func SetChannelArchived(ctx context.Context, db *sql.DB, threadID string, archived bool) (*jsonx.Object, error) {
	var channel *jsonx.Object
	err := orgWrite(ctx, db, func(tx *sql.Tx) error {
		c, err := getChannel(ctx, tx, threadID)
		if err != nil {
			return err
		}
		if c == nil {
			return &OrgError{404, "Not a team channel"}
		}
		var at any
		action := "channel.unarchive"
		if archived {
			at = nowISO()
			action = "channel.archive"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE team_channels SET archived_at = ? WHERE thread_id = ?`, at, threadID); err != nil {
			return err
		}
		detail := jsonx.NewObject()
		detail.Set("threadId", threadID)
		if err := auditTx(ctx, tx, action, detail); err != nil {
			return err
		}
		channel, err = getChannel(ctx, tx, threadID)
		if err == nil && channel == nil {
			err = ErrOrgDefer
		}
		return err
	})
	return channel, err
}

// inviteTTL is createInvite's default ttlMs.
const inviteTTL = 7 * 24 * time.Hour

// CreateInvite is service.ts createInvite(name): {id, code, expiresAt},
// the code returned this once. name nil is undefined (stored NULL).
func CreateInvite(ctx context.Context, db *sql.DB, name any, now time.Time) (*jsonx.Object, error) {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return nil, ErrOrgDefer
	}
	code := base64.RawURLEncoding.EncodeToString(b)
	expiresAt := now.Add(inviteTTL).UTC().Format("2006-01-02T15:04:05.000Z")
	id := sha256Hex(code)
	err := orgWrite(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO team_invites (code_hash, name, created_at, expires_at) VALUES (?, ?, ?, ?)`,
			id, name, now.UTC().Format("2006-01-02T15:04:05.000Z"), expiresAt); err != nil {
			return err
		}
		detail := jsonx.NewObject()
		detail.Set("name", name)
		detail.Set("expiresAt", expiresAt)
		return auditTx(ctx, tx, "invite.create", detail)
	})
	if err != nil {
		return nil, err
	}
	o := jsonx.NewObject()
	o.Set("id", id)
	o.Set("code", code)
	o.Set("expiresAt", expiresAt)
	return o, nil
}

// ChannelsChanged is TeamCore's fanOut('team_channels_changed', {channels})
// to the members connected to the idle listener and the organizer's own
// /ws/team sockets (Local).
func (rt *Runtime) ChannelsChanged(ctx context.Context) {
	l := rt.listener()
	if l == nil || l.backendAddr() != "" || len(l.memberIDs()) == 0 && rt.cfg.Local == nil {
		return
	}
	chans, err := rt.channelsView(ctx)
	if err != nil {
		return
	}
	o := jsonx.NewObject()
	o.Set("channels", chans)
	rt.fanOut(ctx, l, "team_channels_changed", o)
}
