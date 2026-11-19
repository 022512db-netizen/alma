package teamhost

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGoWrites(t *testing.T) {
	f, rt, db, _ := newGoFake(t, `{"team":{"host":{"name":"Crew"}}}`)
	invite := func(code string, name any, expires string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO team_invites (code_hash, name, created_at, expires_at) VALUES (?, ?, 'c', ?)`, sha256Hex(code), name, expires); err != nil {
			t.Fatal(err)
		}
	}
	invite("c1", "Invited", "2999-01-01T00:00:00.000Z")
	invite("c2", nil, "2999-01-01T00:00:00.000Z")
	invite("old", nil, "2000-01-01T00:00:00.000Z")

	for body, want := range map[string]string{
		`{"code":"nope"}`: `403 {"error":"Invalid invite code"}`,
		`{"code":"old"}`:  `403 {"error":"Invite code expired"}`,
		`{"code":""}`:     `400 {"error":"code required"}`,
	} {
		res, got := postJSON(t, rt, "/api/team/join", "", body)
		if s := itoa(res.StatusCode) + " " + got; s != want {
			t.Fatalf("join %s: %s, want %s", body, s, want)
		}
	}
	join := func(body string) map[string]any {
		t.Helper()
		res, got := postJSON(t, rt, "/api/team/join", "", body)
		var o map[string]any
		if res.StatusCode != 200 || json.Unmarshal([]byte(got), &o) != nil {
			t.Fatalf("join %s: %d %s", body, res.StatusCode, got)
		}
		if !strings.HasPrefix(got, `{"token":"alma_tm_`) || !strings.Contains(got, `"teamName":"Crew"}`) {
			t.Fatalf("join answer %s", got)
		}
		return o
	}
	a := join(`{"code":"c1","name":"","avatar":"` + strings.Repeat("ab", 32) + `"}`)
	m := a["member"].(map[string]any)
	if m["name"] != "Invited" || m["avatar"] != strings.Repeat("ab", 32) || m["role"] != "member" || m["joinedAt"] != m["invitedAt"] || len(m["id"].(string)) != 14 {
		t.Fatalf("member %v", m)
	}
	if res, got := postJSON(t, rt, "/api/team/join", "", `{"code":"c1"}`); res.StatusCode != 403 || got != `{"error":"Invite code already used"}` {
		t.Fatalf("reuse: %d %s", res.StatusCode, got)
	}
	b := join(`{"code":"c2","name":"   ","avatar":"nope"}`)
	if bm := b["member"].(map[string]any); bm["name"] != "member" || bm["avatar"] != nil {
		t.Fatalf("member %v", bm)
	}
	var usedBy, detail string
	_ = db.QueryRow(`SELECT used_by FROM team_invites WHERE code_hash = ?`, sha256Hex("c1")).Scan(&usedBy)
	_ = db.QueryRow(`SELECT detail FROM team_audit WHERE actor = ? AND action = 'member.join'`, m["id"]).Scan(&detail)
	if usedBy != m["id"] || detail != `{"name":"Invited"}` {
		t.Fatalf("used_by %q detail %q", usedBy, detail)
	}

	// The new token works, and POST me writes the profile.
	tok := "Bearer " + a["token"].(string)
	if res, got := postJSON(t, rt, "/api/team/me", "Bearer nope", `{"name":"x"}`); res.StatusCode != 401 || got != `{"error":"Unauthorized"}` {
		t.Fatalf("me unauth: %d %s", res.StatusCode, got)
	}
	res, got := postJSON(t, rt, "/api/team/me", tok, `{"name":"  Ann  ","avatar":null}`)
	if res.StatusCode != 200 || !strings.Contains(got, `"name":"Ann","avatar":null,`) || !strings.HasSuffix(got, `"teamName":"Crew"}`) || !strings.Contains(got, `"lastSeenAt":"`) {
		t.Fatalf("me: %d %s", res.StatusCode, got)
	}
	_ = db.QueryRow(`SELECT detail FROM team_audit WHERE action = 'member.profile' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if detail != `{"name":"Ann","avatar":null}` {
		t.Fatalf("profile audit %q", detail)
	}
	postJSON(t, rt, "/api/team/me", tok, `{}`)
	_ = db.QueryRow(`SELECT detail FROM team_audit WHERE action = 'member.profile' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if detail != `{}` {
		t.Fatalf("empty patch audit %q", detail)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Join(f.calls, ",") != "members-changed,members-changed" {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestGoWritesKillSwitch(t *testing.T) {
	t.Setenv(WritesEnv, "1")
	f, rt, db, _ := newGoFake(t, `{}`)
	addMember(t, db, "m1", "Ann", "alma_tm_good")
	postJSON(t, rt, "/api/team/join", "", `{"code":"used"}`)
	postJSON(t, rt, "/api/team/me", "Bearer good", `{"name":"x"}`)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 2 || !strings.HasPrefix(f.calls[0], "join ") || !strings.HasPrefix(f.calls[1], "me ") {
		t.Fatalf("calls %v", f.calls)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
