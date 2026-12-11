package server

// G287: the organizer's channel, share, unshare, archive and invite ops
// (writeTeamForGo) answered in Go while Go hosts the team with Node idle,
// instead of starting Node for a row or two. The gate is the one
// teamHostStatusIdle reads the Team page's status through: hosting on,
// not a member, the idle listener up. Anything Go does not write as
// TeamCore would (teamhost.ErrOrgDefer) still goes to Node.
// ALMA_NODE_TEAM_HOST_ORGWRITES=1 leaves all of them to Node.

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

func (s *Server) teamOrgWrite(ctx context.Context, body *jsonx.Object) (*jsonx.Object, bool) {
	op, _ := body.Val("op").(string)
	switch op {
	case "invite", "channel", "share", "unshare", "archive":
	default:
		return nil, false
	}
	if !teamhost.OrgWritesOn() {
		return nil, false
	}
	status, ok := s.teamHostStatusIdle(ctx, "status")
	if !ok {
		return nil, false
	}
	db := s.DB()
	id, _ := body.Val("id").(string)
	var value any
	var err error
	changed := false
	switch op {
	case "invite":
		var name any
		if n, isStr := body.Val("name").(string); isStr {
			name = n
		}
		hostStatus, _ := jsonx.AsObject(status.Val("hostStatus"))
		var invite *jsonx.Object
		if invite, err = teamhost.CreateInvite(ctx, db, name, time.Now()); err == nil {
			o := jsonx.NewObject()
			o.Set("invite", invite)
			o.Set("port", hostStatus.Val("port"))
			o.Set("relay", status.Val("relay"))
			o.Set("lanAddresses", status.Val("lanAddresses"))
			value = o
		}
	case "channel":
		name, isStr := body.Val("name").(string)
		if !isStr {
			return nil, false // String(name) of anything else
		}
		var ws any
		if w, isStr := body.Val("workspaceId").(string); isStr {
			ws = w
		}
		var c *jsonx.Object
		if c, err = teamhost.CreateChannel(ctx, db, name, ws); err == nil {
			value, changed = c, true
		}
	case "share":
		threadID, isStr := body.Val("threadId").(string)
		if !isStr {
			return nil, false
		}
		var c, thread *jsonx.Object
		if c, thread, err = teamhost.ShareThread(ctx, db, threadID); err == nil {
			value = c
			if thread != nil {
				s.teamThreadUpdated(ctx, thread)
				changed = true
			}
		}
	case "unshare":
		var thread *jsonx.Object
		if changed, thread, err = teamhost.UnshareThread(ctx, db, id); err == nil {
			value = true
			if thread != nil {
				s.teamThreadUpdated(ctx, thread)
			}
		}
	case "archive":
		if inv, isObj := jsonx.AsObject(body.Val("invalid")); isObj {
			st, okS := inv.Val("status").(float64)
			msg, okM := inv.Val("message").(string)
			if !okS || !okM {
				return nil, false
			}
			return orgErrorReply(st, msg), true
		} else if body.Val("invalid") != nil {
			return nil, false
		}
		var c *jsonx.Object
		if c, err = teamhost.SetChannelArchived(ctx, db, id, body.Val("archived") == true); err == nil {
			value, changed = c, true
		}
	}
	var oe *teamhost.OrgError
	if errors.As(err, &oe) {
		return orgErrorReply(float64(oe.Status), oe.Message), true
	}
	if err != nil {
		return nil, false
	}
	log.Printf("[GoTeam] organizer %s written by Go (Node idle)", op)
	if changed {
		s.TeamHost.ChannelsChanged(ctx)
	}
	o := jsonx.NewObject()
	o.Set("value", value)
	return o, true
}

// teamThreadUpdated is TeamCore's broadcastLocal('thread_updated', …):
// the organizer's own windows show the shared mark (Go's hub while Node
// is idle).
func (s *Server) teamThreadUpdated(ctx context.Context, thread *jsonx.Object) {
	if s.Bridge == nil {
		return
	}
	if err := s.Bridge.ThreadSync(ctx, "thread_updated", thread); err != nil {
		log.Printf("[GoTeam] thread_updated: %v", err)
	}
}

func orgErrorReply(status float64, msg string) *jsonx.Object {
	e := jsonx.NewObject()
	e.Set("status", status)
	e.Set("message", msg)
	o := jsonx.NewObject()
	o.Set("error", e)
	return o
}
