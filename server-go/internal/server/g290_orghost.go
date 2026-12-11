package server

// G290: the organizer's host settings ops (enable, disable, relay,
// team-name) answered in Go while Node is idle, whether Go hosts the team
// already or nothing is hosted yet: writeHostSettings(patch) is
// persistTeamHostSettings (Settings.Mutate + PersistHost, settings_updated)
// and syncTeamHostFromSettings (teamHostIdle), and the answer is the op's
// hostParts. A write after which Go would not host as Node does (a relay
// code Node mints, a port change while hosting, a member of a team) goes
// to Node. Kill switch: ALMA_NODE_TEAM_HOST_ORGWRITES=1, as G287's.

import (
	"context"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/teamhost"
	"github.com/yetone/alma/server-go/internal/teamws"
)

// teamHostPatchKeys are what PUT /api/team/host/enable builds, by type.
var teamHostPatchKeys = map[string]string{
	"enabled": "bool", "port": "number", "name": "string", "teamName": "string", "email": "string", "relay": "bool",
}

func (s *Server) teamOrgHost(ctx context.Context, body *jsonx.Object) (*jsonx.Object, bool) {
	op, _ := body.Val("op").(string)
	patch := jsonx.NewObject()
	withRelay := false
	switch op {
	case "enable":
		p, ok := jsonx.AsObject(body.Val("patch"))
		if !ok {
			return nil, false
		}
		for _, k := range p.Keys() {
			v := p.Val(k)
			switch teamHostPatchKeys[k] {
			case "bool":
				_, ok = v.(bool)
			case "number":
				_, ok = v.(float64)
			case "string":
				_, ok = v.(string)
			default:
				ok = false
			}
			if !ok {
				return nil, false
			}
		}
		patch, withRelay = p, true
	case "disable":
		patch.Set("enabled", false)
	case "relay":
		patch.Set("relay", body.Val("enabled") == true)
		withRelay = true
	case "team-name":
		name, _ := body.Val("teamName").(string)
		patch.Set("teamName", name)
	default:
		return nil, false
	}
	if !teamhost.OrgWritesOn() || s.TeamHost == nil {
		return nil, false
	}
	_, hosting := s.teamHostStatusIdle(ctx, "status")
	if !hosting {
		if _, _, none := s.teamNone(ctx); !none {
			return nil, false
		}
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, false
	}
	next, _ := jsonx.AsObject(jsonx.DeepClone(st))
	if next == nil {
		next = jsonx.NewObject()
	}
	if !teamhost.PersistHost(next, patch) {
		return nil, false
	}
	cfg, ok := teamhost.HostSettings(next)
	if !ok {
		return nil, false
	}
	if cfg.Val("enabled") == true {
		if !s.teamHostGo(ctx, next) {
			return nil, false
		}
		if port, _, up := s.TeamHost.IdleHost(); up && float64(port) != cfg.Val("port") {
			return nil, false // Node's stopHost and startHost on the new port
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
		return nil, false
	}
	s.Settings.Broadcast("settings_updated", saved)
	relayWas := s.TeamHost.RelayStatus().State != "stopped"
	s.teamHostIdle(ctx)

	out, nowHosting := s.teamHostStatusIdle(ctx, "status")
	if !nowHosting {
		db, st, none := s.teamNone(ctx)
		if !none {
			return nil, false // Node, woken by teamHostIdle, answers it again
		}
		o := jsonx.NewObject()
		o.Set("hosting", false)
		o.Set("member", false)
		if out, ok = s.teamStatusIdle(ctx, db, st, o, teamws.IdleStatus(), nil); !ok {
			return nil, false
		}
	}
	hs, _ := jsonx.AsObject(out.Val("hostStatus"))
	switch {
	case nowHosting && !hosting: // startHost's broadcastLocal
		s.teamStatusLocal(ctx, hs)
	case hosting && !nowHosting: // stopHost's, then the tunnel's
		s.teamStatusLocal(ctx, hs)
		if relayWas {
			if data, ok := teamStatusData(out); ok {
				s.teamStatusLocal(ctx, data)
			}
		}
	}
	if op == "team-name" && nowHosting {
		s.TeamHost.MembersChanged(ctx)
	}
	log.Printf("[GoTeam] organizer %s written by Go (Node idle)", op)
	value := jsonx.NewObject()
	value.Set("hostSettings", out.Val("hostSettings"))
	value.Set("hostStatus", hs)
	if withRelay {
		value.Set("lanAddresses", out.Val("lanAddresses"))
		value.Set("relay", out.Val("relay"))
	}
	o := jsonx.NewObject()
	o.Set("value", value)
	return o, true
}

// teamStatusLocal is TeamCore's broadcastLocal('team_status', data): the
// organizer's windows (/ws/threads) and /ws/team sockets.
func (s *Server) teamStatusLocal(ctx context.Context, data *jsonx.Object) {
	if s.Bridge != nil {
		if err := s.Bridge.ThreadSync(ctx, "team_status", data); err != nil {
			log.Printf("[GoTeam] team_status: %v", err)
		}
	}
	s.TeamWS.Broadcast(teamws.StatusFrame(data, time.Now()))
}
