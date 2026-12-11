package server

import (
	"context"
	"regexp"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func g289Op(t *testing.T, s *Server, body string) *jsonx.Object {
	t.Helper()
	o, ok := s.teamOrgAdmin(context.Background(), g287Obj(t, body))
	if !ok {
		t.Fatalf("%s: left to Node", body)
	}
	return o
}

// TestG289OrgPolicy: the policy op is setPolicy (merged over the stored
// policy, normalized, stored, audited) and its team_policy fan-out, the
// organizer's /ws/team included.
func TestG289OrgPolicy(t *testing.T) {
	s, srv, _ := g288WS(t)
	db := s.DB()
	c := g288Dial(t, srv)
	g288Next(t, c) // the connect frame

	got := g289Op(t, s, `{"op":"policy","patch":{"mode":"topics","topics":[" Go ","go",3,"Rust"],"rate":{"perMember":5.7}}}`)
	re := regexp.MustCompile(`^\{"value":\{"mode":"topics","topics":\["Go","Rust"\],"rate":\{"perMember":5,"perChannel":null\},"updatedAt":"[0-9T:.Z-]{24}"\}\}$`)
	if !re.MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("policy %s", jsonx.MarshalString(got))
	}
	var data string
	if err := db.QueryRow(`SELECT data FROM team_policy WHERE id = 1`).Scan(&data); err != nil ||
		data != `{"mode":"topics","topics":["Go","Rust"],"rate":{"perMember":5,"perChannel":null}}` {
		t.Fatalf("row %s %v", data, err)
	}
	if a, d := g287Audit(t, db); a != "policy.update" || d != `{"mode":"topics","topics":2,"rate":{"perMember":5,"perChannel":null}}` {
		t.Fatalf("audit %s %s", a, d)
	}
	f := g288Next(t, c)
	v, _ := jsonx.AsObject(got.Val("value"))
	if f.Val("type") != "team_policy" || jsonx.MarshalString(f.Val("data")) != jsonx.MarshalString(v) {
		t.Fatalf("frame %s", jsonx.MarshalString(f))
	}

	// A second patch keeps what it leaves out; rate keys merge.
	got = g289Op(t, s, `{"op":"policy","patch":{"rate":{"perChannel":7}}}`)
	if !regexp.MustCompile(`^\{"value":\{"mode":"topics","topics":\["Go","Rust"\],"rate":\{"perMember":5,"perChannel":7\},`).MatchString(jsonx.MarshalString(got)) {
		t.Fatalf("merged %s", jsonx.MarshalString(got))
	}
	g288Next(t, c)

	// The route's 400 is the op's answer, nothing written.
	got = g289Op(t, s, `{"op":"policy","invalid":{"status":400,"message":"rate must be an object"}}`)
	if jsonx.MarshalString(got) != `{"error":{"status":400,"message":"rate must be an object"}}` {
		t.Fatalf("invalid %s", jsonx.MarshalString(got))
	}
	// A rate Node would read differently goes to Node.
	if _, ok := s.teamOrgAdmin(context.Background(), g287Obj(t, `{"op":"policy","patch":{"rate":{"perMember":"5"}}}`)); ok {
		t.Fatal("string rate answered in Go")
	}
}

// TestG289OrgRevoke: revoke is revokeMember (the row, its audit row), then
// team_status (hostStatus, no relay) and team_members_changed; an unknown
// id is a 404 with the audit row Node writes anyway.
func TestG289OrgRevoke(t *testing.T) {
	s, srv, synced := g288WS(t)
	db := s.DB()
	if _, err := db.Exec(`INSERT INTO team_members (id, name, status, token_hash, invited_at, joined_at) VALUES ('m1', 'Ann', 'active', 'h', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`); err != nil {
		t.Fatal(err)
	}
	c := g288Dial(t, srv)
	g288Next(t, c)
	*synced = nil

	got := g289Op(t, s, `{"op":"revoke","id":"m1"}`)
	v, _ := jsonx.AsObject(got.Val("value"))
	if v.Val("id") != "m1" || v.Val("status") != "revoked" || v.Val("revokedAt") == nil {
		t.Fatalf("revoke %s", jsonx.MarshalString(got))
	}
	var hash any
	if err := db.QueryRow(`SELECT token_hash FROM team_members WHERE id = 'm1'`).Scan(&hash); err != nil || hash != nil {
		t.Fatalf("token %v %v", hash, err)
	}
	if a, d := g287Audit(t, db); a != "member.revoke" || d != `{"id":"m1"}` {
		t.Fatalf("audit %s %s", a, d)
	}
	f := g288Next(t, c)
	d, _ := jsonx.AsObject(f.Val("data"))
	if f.Val("type") != "team_status" || d.Val("running") != true || d.Val("relay") != nil {
		t.Fatalf("status frame %s", jsonx.MarshalString(f))
	}
	if len(*synced) != 1 || (*synced)[0].typ != "team_status" {
		t.Fatalf("thread sync %+v", *synced)
	}
	f = g288Next(t, c)
	d, _ = jsonx.AsObject(f.Val("data"))
	if f.Val("type") != "team_members_changed" || !regexp.MustCompile(`"id":"m1","name":"Ann","avatar":null,"status":"revoked","online":false`).MatchString(jsonx.MarshalString(d)) {
		t.Fatalf("members frame %s", jsonx.MarshalString(f))
	}

	got = g289Op(t, s, `{"op":"revoke","id":"nope"}`)
	if jsonx.MarshalString(got) != `{"error":{"status":404,"message":"No such member"}}` {
		t.Fatalf("unknown %s", jsonx.MarshalString(got))
	}
	if a, d := g287Audit(t, db); a != "member.revoke" || d != `{"id":"nope"}` {
		t.Fatalf("audit %s %s", a, d)
	}
}

// TestG289OrgMe: the organizer's own name is stored in team.host and the
// members view goes out again.
func TestG289OrgMe(t *testing.T) {
	s, srv, _ := g288WS(t)
	c := g288Dial(t, srv)
	g288Next(t, c)

	got := g289Op(t, s, `{"op":"me","patch":{"name":"Neo"}}`)
	v, _ := jsonx.AsObject(got.Val("value"))
	if v.Val("id") != "organizer" || v.Val("name") != "Neo" || v.Val("email") != "org@example.invalid" || v.Keys()[3] != "avatar" {
		t.Fatalf("me %s", jsonx.MarshalString(got))
	}
	st, err := s.Settings.Stored(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	team, _ := jsonx.AsObject(st.Val("team"))
	host, _ := jsonx.AsObject(team.Val("host"))
	if host.Val("name") != "Neo" || host.Val("enabled") != true || host.Val("avatar") != nil {
		t.Fatalf("stored %s", jsonx.MarshalString(host))
	}
	if !s.TeamHost.Idle() {
		t.Fatal("stopped hosting")
	}
	f := g288Next(t, c)
	if f.Val("type") != "team_members_changed" || !regexp.MustCompile(`"name":"Neo"`).MatchString(jsonx.MarshalString(f.Val("data"))) {
		t.Fatalf("members frame %s", jsonx.MarshalString(f))
	}
	// Keys the route never sends go to Node.
	if _, ok := s.teamOrgAdmin(context.Background(), g287Obj(t, `{"op":"me","patch":{"avatar":"x"}}`)); ok {
		t.Fatal("avatar answered in Go")
	}
}
