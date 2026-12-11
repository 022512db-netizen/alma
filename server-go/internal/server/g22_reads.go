package server

// G22: state a lazy Node child would only build when it starts, answered
// while it is idle.
//
//   - GET /api/activity-recorder/config: with no settings.activityRecorder
//     (a section makes Node start at boot, lazyBootNeed) the recorder a
//     Node started now builds holds normalizeConfig(DEFAULT_CONFIG), its
//     outputDir under the child's HOME. Kill switch
//     ALMA_NODE_GEN_LAZY_ACTIVITY=1 (with G19b's status answer).
//   - The team reads (readTeamForGo) of a server that neither hosts a team
//     nor is a member of one: TeamCore hosts only when settings.team.host
//     is enabled (which wakes Node at boot), the membership is the
//     team_membership row, and a fresh TeamCore holds no draft. The routes
//     answer 409 "Not a member of any team" (drafts {draft:null}) without
//     Node. Kill switch ALMA_NODE_GEN_LAZY_TEAM=1.

import (
	"context"
	"database/sql"
	"net"
	"runtime"
	"sort"
	"strings"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mobilerelay"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

func (s *Server) activityConfigIdle(ctx context.Context) (*jsonx.Object, bool) {
	if runtime.GOOS == "windows" || !s.idleFor("ACTIVITY") || s.recOwned() { // G24: Go's recorder answers
		return nil, false
	}
	if lazyIdleOn("ACTIVITYSVC") { // G23: the recorder Go stands in for
		cfg, ok := s.activityIdleConfig(ctx)
		if ok {
			s.activityOwed.Store(true) // Node's GET /config runs ensureActivityServices()
		}
		return cfg, ok
	}
	home := s.nodeHome()
	if home == "" {
		return nil, false
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, false
	}
	var section any
	if st != nil { // nil: no settings row yet, Node's default too
		section = st.Val("activityRecorder")
	}
	if section != nil {
		return nil, false // Node's config is the section's
	}
	cfg, ok := activity.RecorderConfig(home, section)
	if !ok {
		return nil, false
	}
	s.activityOwed.Store(true) // Node's GET /config runs ensureActivityServices()
	return cfg, true
}

// teamIdleReads are the reads whose answer, hosting nothing and a member
// of nothing, carries no state.
var teamIdleReads = map[string]bool{
	"channels": true, "messages": true, "file": true, "search": true,
	"policy": true, "members": true, "drafts": true, "status": true,
}

func (s *Server) teamRead(ctx context.Context, what string, args map[string]string) (*jsonx.Object, error) {
	// G323: a read that came while the launch's lazyBoot runs waits for it:
	// the boot starts the member's watcher and the host's listener in Go
	// (teamMemberIdle, teamHostIdle), and the desktop app's first GET
	// /api/team/status at launch found neither and woke Node.
	s.awaitLazyBoot(ctx)
	if o, ok := s.teamReadIdle(ctx, what); ok {
		return o, nil
	}
	if o, ok := s.teamMemberRead(ctx, what); ok { // G226
		return o, nil
	}
	if o, ok := s.teamHostListIdle(ctx, what); ok { // G242
		return o, nil
	}
	if o, ok := s.teamHostStatusIdle(ctx, what); ok { // G283
		return o, nil
	}
	return s.Bridge.TeamRead(httpx.WithDeferWhy(ctx, s.teamReadWhy(ctx, what)), what, args) // G367
}

// teamNone reports, while Node is idle, a server hosting no team and a
// member of none (with the db and stored settings it read).
func (s *Server) teamNone(ctx context.Context) (*sql.DB, *jsonx.Object, bool) {
	if !s.idleFor("TEAM") {
		return nil, nil, false
	}
	db := s.DB()
	if db == nil {
		return nil, nil, false
	}
	var one int
	if err := db.QueryRowContext(ctx, "SELECT 1 FROM team_membership WHERE id = 1").Scan(&one); err != sql.ErrNoRows {
		return nil, nil, false // a member, or a table Go cannot read
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, nil, false
	}
	team, _ := jsonx.AsObject(field(st, "team"))
	if host, _ := jsonx.AsObject(field(team, "host")); field(host, "enabled") == true {
		return nil, nil, false // a woken Node hosts
	}
	return db, st, true
}

func (s *Server) teamReadIdle(ctx context.Context, what string) (*jsonx.Object, bool) {
	if !teamIdleReads[what] {
		return nil, false
	}
	db, st, ok := s.teamNone(ctx)
	if !ok {
		return nil, false
	}
	o := jsonx.NewObject()
	o.Set("hosting", false)
	o.Set("member", false)
	if what == "drafts" {
		o.Set("value", nil)
	}
	if what == "status" {
		client := jsonx.NewObject()
		client.Set("joined", false)
		for _, k := range []string{"hostUrl", "memberId", "name", "email", "avatar", "teamName"} {
			client.Set(k, nil)
		}
		client.Set("state", "idle")
		client.Set("lastError", nil)
		return s.teamStatusIdle(ctx, db, st, o, client, nil)
	}
	return o, true
}

// teamWrite runs a writeTeamForGo op, answering while Node is idle the ops
// that, hosting nothing and a member of nothing, throw before any state is
// touched (G23):
//   - policy: 409 "Only the organizer sets the policy";
//   - invite, archive: 409 "Enable hosting first";
//   - draft, and submit with no gallery file to inline: TeamClient.request's
//     409 "Not a member of any team";
//   - draft-clear: a fresh TeamCore holds no draft, so {value: null}.
//
// The rest (me, join, leave, enable, the channel and member writes) change
// settings, rows or the client, and are Node's.
func (s *Server) teamWrite(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error) {
	s.awaitLazyBoot(ctx) // G323, as teamRead
	if o, ok := s.teamInviteRevoke(ctx, body); ok {
		return o, nil
	}
	if o, ok := s.teamWriteIdle(ctx, body); ok {
		return o, nil
	}
	if o, ok := s.teamOrgWrite(ctx, body); ok {
		return o, nil
	}
	if o, ok := s.teamOrgAdmin(ctx, body); ok { // G289
		return o, nil
	}
	if o, ok := s.teamOrgHost(ctx, body); ok { // G290
		return o, nil
	}
	return s.Bridge.TeamWrite(ctx, body)
}

// teamInviteRevoke runs the invite-revoke op in Go, Node up or not: it
// is one row of team_invites and its audit row, no TeamCore state.
func (s *Server) teamInviteRevoke(ctx context.Context, body *jsonx.Object) (*jsonx.Object, bool) {
	if op, _ := body.Val("op").(string); op != "invite-revoke" {
		return nil, false
	}
	id, _ := body.Val("id").(string)
	revoked, ok := teamhost.RevokeInvite(ctx, s.DB(), id)
	if !ok {
		return nil, false
	}
	o := jsonx.NewObject()
	if revoked {
		o.Set("value", true)
		return o, true
	}
	e := jsonx.NewObject()
	e.Set("status", float64(404))
	e.Set("message", "No such open invite")
	o.Set("error", e)
	return o, true
}

func (s *Server) teamWriteIdle(ctx context.Context, body *jsonx.Object) (*jsonx.Object, bool) {
	op, _ := body.Val("op").(string)
	msg := ""
	switch op {
	case "policy":
		msg = "Only the organizer sets the policy"
	case "invite", "archive":
		msg = "Enable hosting first"
	case "draft":
		msg = "Not a member of any team"
	case "submit":
		// The gallery images are read before the request throws.
		b, _ := jsonx.AsObject(body.Val("body"))
		if files, ok := field(b, "files").([]any); ok {
			for _, f := range files {
				if fo, ok := jsonx.AsObject(f); ok {
					if _, isStr := fo.Val("url").(string); isStr {
						return nil, false
					}
				}
			}
		}
		msg = "Not a member of any team"
	case "draft-clear":
	default:
		return nil, false
	}
	if _, _, ok := s.teamNone(ctx); !ok {
		return nil, false
	}
	o := jsonx.NewObject()
	if msg == "" {
		o.Set("value", nil)
		return o, true
	}
	e := jsonx.NewObject()
	e.Set("status", float64(409))
	e.Set("message", msg)
	o.Set("error", e)
	return o, true
}

// teamStatusIdle fills readTeamForGo's status read for a server hosting
// nothing and a member of nothing: readTeamHostSettings, a TeamCore that
// is not hosting (hostStatus), the LAN addresses, the team relay (Go's
// tunnel, stopped: teamRelayStatus) and a TeamClient with no membership.
// Kill switch ALMA_NODE_GEN_LAZY_TEAMSTATUS=1.
func (s *Server) teamStatusIdle(ctx context.Context, db *sql.DB, st *jsonx.Object, o *jsonx.Object, client *jsonx.Object, membership any) (*jsonx.Object, bool) {
	if !lazyIdleOn("TEAMSTATUS") {
		return nil, false
	}
	hs, ok := teamhost.HostSettings(st)
	if !ok {
		return nil, false
	}
	var channels, members float64
	if db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_channels").Scan(&channels) != nil ||
		db.QueryRowContext(ctx, "SELECT COUNT(*) FROM team_members WHERE status = 'active'").Scan(&members) != nil {
		return nil, false
	}
	hostStatus := jsonx.NewObject()
	hostStatus.Set("running", false)
	hostStatus.Set("port", nil)
	hostStatus.Set("connectedMembers", []any{})
	hostStatus.Set("channels", channels)
	hostStatus.Set("members", members)
	signedIn, email, ok := mobilerelay.StoredSignIn(st)
	if !ok {
		return nil, false
	}
	relay := jsonx.NewObject()
	relay.Set("enabled", hs.Val("relay"))
	relay.Set("signedIn", signedIn)
	relay.Set("accountEmail", email)
	relay.Set("url", nil)
	relay.Set("state", "stopped")
	relay.Set("lastError", nil)
	o.Set("hostSettings", hs)
	o.Set("hostStatus", hostStatus)
	o.Set("lanAddresses", lanAddresses())
	o.Set("relay", relay)
	o.Set("client", client)
	o.Set("hostName", hs.Val("name"))
	o.Set("membership", membership)
	return o, true
}

// lanAddresses is team/api.ts lanAddresses: the non-internal IPv4
// addresses, link-local left out, 192.168.* first, then 10.*.
func lanAddresses() []any {
	var out []string
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil {
				continue
			}
			ip := ip4.String()
			if strings.HasPrefix(ip, "169.254.") {
				continue
			}
			out = append(out, ip)
		}
	}
	rank := func(ip string) int {
		switch {
		case strings.HasPrefix(ip, "192.168."):
			return 0
		case strings.HasPrefix(ip, "10."):
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	res := make([]any, len(out))
	for i, ip := range out {
		res[i] = ip
	}
	return res
}

// herdrIdle is the idle child's environment for herdr's info and setup
// (herdr/g22idle.go). Kill switch ALMA_NODE_GEN_LAZY_HERDRINFO=1.
func (s *Server) herdrIdle(ctx context.Context) (herdr.IdleEnv, bool) {
	if !s.idleFor("HERDRINFO") || s.Health == nil {
		return herdr.IdleEnv{}, false
	}
	home := s.nodeHome()
	if home == "" {
		return herdr.IdleEnv{}, false
	}
	return herdr.IdleEnv{Env: s.nodeGetenv, Home: home, Host: s.Health.Name(ctx)}, true
}

// personalHerdrChatsIdle is followedHerdrChats() for an idle Node child on
// a machine with no herdr: its hub is offline, so none. Kill switch
// ALMA_NODE_GEN_LAZY_PERSONALRUNS=1.
func (s *Server) personalHerdrChatsIdle(ctx context.Context) ([]any, bool) {
	if !s.idleFor("PERSONALRUNS") {
		return nil, false
	}
	e, ok := s.herdrIdle(ctx)
	if !ok || !herdr.IdleOffline(e) {
		return nil, false
	}
	return []any{}, true
}
