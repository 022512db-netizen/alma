package teamhost

import (
	"context"
	"strings"
	"testing"
)

func TestG204RevokeInvite(t *testing.T) {
	_, _, db, _ := newGoFake(t, "")
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO team_invites (code_hash, name, created_at, expires_at) VALUES ('` + strings.Repeat("a", 64) + `', NULL, 'c', 'e')`,
		`INSERT INTO team_invites (code_hash, name, created_at, expires_at, used_by) VALUES ('used', NULL, 'c', 'e', 'm1')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if revoked, ok := RevokeInvite(ctx, db, strings.Repeat("a", 64)); !revoked || !ok {
		t.Fatalf("open invite: %v %v", revoked, ok)
	}
	for _, id := range []string{strings.Repeat("a", 64), "used", "nope"} {
		if revoked, ok := RevokeInvite(ctx, db, id); revoked || !ok {
			t.Fatalf("%s: %v %v", id, revoked, ok)
		}
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM team_invites`).Scan(&n)
	var actor, detail string
	_ = db.QueryRow(`SELECT actor, detail FROM team_audit WHERE action = 'invite.revoke'`).Scan(&actor, &detail)
	if n != 1 || actor != "organizer" || detail != `{"id":"aaaaaaaaaaaa"}` {
		t.Fatalf("rows %d, audit %q %q", n, actor, detail)
	}
	// A cut through a surrogate pair, no database, the kill switch: Node's.
	if _, ok := RevokeInvite(ctx, db, strings.Repeat("a", 11)+"😀"); ok {
		t.Fatal("surrogate cut answered")
	}
	if _, ok := RevokeInvite(ctx, nil, "x"); ok {
		t.Fatal("nil db answered")
	}
	t.Setenv(RevokeInviteEnv, "1")
	if _, ok := RevokeInvite(ctx, db, "used"); ok {
		t.Fatal("kill switch answered")
	}
}
