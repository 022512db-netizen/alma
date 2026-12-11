package server

// G289: the organizer's policy, revoke and me ops (writeTeamForGo)
// answered in Go while Go hosts the team with Node idle, behind the same
// gate and kill switch as G287's (ALMA_NODE_TEAM_HOST_ORGWRITES=1).
// invite-revoke is Go's already, Node up or not (teamInviteRevoke).

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teamhost"
	"github.com/yetone/alma/server-go/internal/teamws"
)

func (s *Server) teamOrgAdmin(ctx context.Context, body *jsonx.Object) (*jsonx.Object, bool) {
	op, _ := body.Val("op").(string)
	switch op {
	case "policy", "revoke", "me":
	default:
		return nil, false
	}
	if !teamhost.OrgWritesOn() {
		return nil, false
	}
	if _, ok := s.teamHostStatusIdle(ctx, "status"); !ok {
		return nil, false
	}
	var value any
	var err error
	switch op {
	case "policy":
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
		patch, isObj := jsonx.AsObject(body.Val("patch"))
		if !isObj {
			if body.Val("patch") != nil {
				return nil, false
			}
			patch = jsonx.NewObject()
		}
		var p *jsonx.Object
		if p, err = teamhost.SetPolicy(ctx, s.DB(), patch); err == nil {
			value = p
			defer s.TeamHost.OrgFanOut(ctx, "team_policy", p)
		}
	case "revoke":
		id, _ := body.Val("id").(string)
		var m *jsonx.Object
		if m, err = teamhost.RevokeMember(ctx, s.DB(), id); err == nil {
			value = m
			defer s.teamMemberRevoked(ctx, id)
		}
	case "me":
		patch, isObj := jsonx.AsObject(body.Val("patch"))
		if !isObj {
			if body.Val("patch") != nil {
				return nil, false
			}
			patch = jsonx.NewObject()
		}
		var me *jsonx.Object
		if me, err = s.teamOrgMe(ctx, patch); err == nil {
			value = me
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
	o := jsonx.NewObject()
	o.Set("value", value)
	return o, true
}

// teamMemberRevoked is the rest of TeamCore.revokeMember: the member's
// sockets closed, broadcastLocal('team_status', hostStatus()) (no relay
// in it), then membersChanged.
func (s *Server) teamMemberRevoked(ctx context.Context, id string) {
	s.TeamHost.Disconnect(id)
	if out, ok := s.teamHostStatusIdle(ctx, "status"); ok {
		if hs, ok := jsonx.AsObject(out.Val("hostStatus")); ok {
			if s.Bridge != nil {
				if err := s.Bridge.ThreadSync(ctx, "team_status", hs); err != nil {
					log.Printf("[GoTeam] team_status: %v", err)
				}
			}
			s.TeamWS.Broadcast(teamws.StatusFrame(hs, time.Now()))
		}
	}
	s.TeamHost.MembersChanged(ctx)
}

// teamOrgMe is the me op for the organizer: writeHostSettings(patch)
// (persistTeamHostSettings and its settings_updated broadcast, then
// syncTeamHostFromSettings), membersChanged, and the organizer as
// readHostSettings reads it.
func (s *Server) teamOrgMe(ctx context.Context, patch *jsonx.Object) (*jsonx.Object, error) {
	for _, k := range patch.Keys() {
		if _, isStr := patch.Val(k).(string); !isStr || (k != "name" && k != "email") {
			return nil, teamhost.ErrOrgDefer // not what PUT /api/team/me builds
		}
	}
	saved, err := s.Settings.Mutate(ctx, func(cur *jsonx.Object) error {
		if !teamhost.PersistHost(cur, patch) {
			return errTeamPrep
		}
		if _, ok := teamhost.HostSettings(cur); !ok {
			return errTeamPrep
		}
		return nil
	})
	if err != nil {
		return nil, teamhost.ErrOrgDefer
	}
	s.Settings.Broadcast("settings_updated", saved)
	s.teamHostIdle(ctx)
	s.TeamHost.MembersChanged(ctx)
	h, ok := teamhost.HostSettings(saved)
	if !ok {
		return nil, teamhost.ErrOrgDefer
	}
	o := jsonx.NewObject()
	o.Set("id", "organizer")
	o.Set("name", h.Val("name"))
	o.Set("email", h.Val("email"))
	o.Set("avatar", h.Val("avatar"))
	return o, nil
}
