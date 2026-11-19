//go:build contract

package contract

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestCtTeamHostGo records what the member listener reads and writes in
// the team tables itself in go mode (ALMA_NODE_TEAM_HOST_READS and
// ALMA_NODE_TEAM_HOST_WRITES unset): auth, GET me/members/policy/files,
// the /ws/team hello, POST join and POST me with their rows and audit, and
// the catch-all. Recorded in node mode (CT_UPDATE_GOLDEN=1); go, go-proxy
// and either kill switch must match byte for byte. Hosting runs on a free
// loopback port with the relay off; nothing leaves the machine.
//
// It sets the team policy, so its file name sorts after
// ct_team_host_relay_test.go (see TestCtTeamB38).
func TestCtTeamHostGo(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	data := os.Getenv("ALMA_CT_DATA")
	rec := &b32Rec{}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	stamp := regexp.MustCompile(`"(updatedAt|joinedAt|invitedAt|lastSeenAt|revokedAt|ts|timestamp)":"[^"]*"`)
	norm := func(res *ctResp) *ctResp {
		res.Body = stamp.ReplaceAll(res.Body, []byte(`"$1":"<T>"`))
		res.Header.Del("Etag")
		return res
	}
	sha := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

	h, _ := ctHostTeam(t, c)
	rec.repl = append(rec.repl, h.name, "<TEAM>", ":"+itoa(h.port), ":<PORT>")
	c.put("/api/team/me", map[string]any{"email": "  CT.Host@Example.COM "}).Want(200)
	t.Cleanup(func() { c.put("/api/team/me", map[string]any{"email": ""}) })
	lc := h.listener(t, "")
	with := func(auth string) *ctClient {
		cl := h.listener(t, "")
		cl.hdr.Set("Authorization", auth)
		return cl
	}

	// ---- join (POST /api/team/join) ------------------------------------------
	ids := map[string]bool{}
	var tokens []string
	join := func(label, code, body string) map[string]any {
		t.Helper()
		res := lc.post("/api/team/join", raw(strings.Replace(body, "$CODE", code, 1)))
		var o map[string]any
		if json.Unmarshal(res.Body, &o) != nil || res.Status != 200 {
			rec.resp("join "+label, res, false)
			return nil
		}
		id := str(dig(o, "member", "id"))
		tok := str(o["token"])
		ids[id] = true
		tokens = append(tokens, tok)
		rec.repl = append(rec.repl, id, "<M"+itoa(len(tokens))+">", tok, "<TOK"+itoa(len(tokens))+">",
			strings.TrimPrefix(tok, "alma_tm_"), "<HEX"+itoa(len(tokens))+">")
		rec.line("join %s -> 200 member=%s teamName=%v token-shape=%v", label, memberLine(o["member"]), o["teamName"],
			regexpMatch(`^alma_tm_[0-9a-f]{48}$`, tok) && regexpMatch(`^m_[0-9a-f]{12}$`, id))
		rec.resp("  join "+label+" raw", norm(res), true)
		// The rows the redeem wrote.
		var name, role, status, hash, invited, joined string
		var avatar, seen sql.NullString
		if err := db.QueryRow(`SELECT name, avatar, role, status, token_hash, invited_at, joined_at, last_seen_at FROM team_members WHERE id = ?`, id).
			Scan(&name, &avatar, &role, &status, &hash, &invited, &joined, &seen); err != nil {
			t.Fatal(err)
		}
		rec.line("  row name=%q avatar=%v role=%s status=%s hash-ok=%v joined=invited:%v seen=%v", name, avatar.String, role, status, hash == sha(tok), invited == joined, seen.Valid)
		var usedBy, usedAt sql.NullString
		_ = db.QueryRow(`SELECT used_by, used_at FROM team_invites WHERE code_hash = ?`, sha(code)).Scan(&usedBy, &usedAt)
		rec.line("  invite used_by=%s used_at=joined:%v", rec.norm(usedBy.String), usedAt.String == joined)
		var detail string
		_ = db.QueryRow(`SELECT detail FROM team_audit WHERE actor = ? AND action = 'member.join'`, id).Scan(&detail)
		rec.line("  audit %s", detail)
		return o
	}
	invite := func(name any) string {
		inv := c.post("/api/team/host/invites", map[string]any{"name": name}).Want(200).Obj()
		return str(inv["code"])
	}
	a := join("named", invite("ct inv a"), `{"code":"$CODE","name":"  CT Ann  ","avatar":"`+strings.Repeat("ab", 32)+`"}`)
	join("invite name", invite("  CT Invited  "), `{"code":"$CODE","name":"","avatar":"NOPE"}`)
	join("blank name", invite(nil), `{"code":"$CODE","name":"   "}`)
	join("long name", invite(nil), `{"code":"$CODE","name":"`+strings.Repeat("é", 70)+`","avatar":5}`)
	join("non-string name", invite("ct inv e"), `{"code":"$CODE","name":5}`)
	used := invite("ct used")
	join("first use", used, `{"code":"$CODE"}`)
	join("used", used, `{"code":"$CODE","name":"again"}`)
	join("invalid", "ct-no-such-"+uniq("c"), `{"code":"$CODE"}`)
	expired := uniq("ct-expired")
	ctExec(t, db, `INSERT INTO team_invites (code_hash, name, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		sha(expired), "late", "2020-01-01T00:00:00.000Z", "2020-01-02T00:00:00.000Z")
	join("expired", expired, `{"code":"$CODE"}`)
	tokA := tokens[0]
	idA := str(dig(a, "member", "id"))

	// ---- auth ---------------------------------------------------------------
	for _, auth := range []string{"", "Bearer", "Bearer ", "bearer " + tokA, "Basic " + tokA, "Bearer x" + tokA,
		"Bearer " + strings.TrimPrefix(tokA, "alma_tm_"), "Bearer alma_tm_" + strings.Repeat("0", 48), "Bearer " + tokA + " x"} {
		rec.resp("me auth="+auth, with(auth).get("/api/team/me"), auth == "")
	}
	var seen sql.NullString
	_ = db.QueryRow(`SELECT last_seen_at FROM team_members WHERE id = ?`, idA).Scan(&seen)
	rec.line("seen before GET me=%v", seen.Valid)
	rec.resp("me", norm(with("Bearer   "+tokA+"  ").get("/api/team/me")), true)
	_ = db.QueryRow(`SELECT last_seen_at FROM team_members WHERE id = ?`, idA).Scan(&seen)
	rec.line("seen after GET me=%v", seen.Valid)

	// ---- the member socket ---------------------------------------------------
	mc := h.listener(t, tokA)
	mws := teamListenerWS(t, h, tokA)
	mws.waitFor(0, 10*time.Second, "team_hello", isType("team_hello"))
	for _, f := range mws.rawSince(0) {
		if strings.HasPrefix(f, `{"type":"team_hello"`) {
			rec.line("ws hello %s", stamp.ReplaceAllString(f, `"$1":"<T>"`))
		}
	}
	if _, err := teamDialWS(t, "ws"+strings.TrimPrefix(h.base, "http")+"/ws/team?token="+tokens[1]+"&x=%41"); err != nil {
		rec.line("ws escaped query -> %v", err)
	} else {
		rec.line("ws escaped query -> open")
	}
	if _, err := teamDialWS(t, "ws"+strings.TrimPrefix(h.base, "http")+"/ws/team?token=alma_tm_nope"); err != nil {
		if de, ok := err.(*teamDialErr); ok {
			rec.line("ws bad token -> %d", de.status)
		}
	}

	// members: only this test's, in order, with online from the sockets.
	members := func(label string, body []byte) {
		var v struct {
			Type      string          `json:"type"`
			Organizer json.RawMessage `json:"organizer"`
			Members   []json.RawMessage
			Data      *struct {
				Organizer json.RawMessage   `json:"organizer"`
				Members   []json.RawMessage `json:"members"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &v); err != nil {
			rec.line("%s: %s", label, body)
			return
		}
		if v.Data != nil {
			v.Organizer, v.Members = v.Data.Organizer, v.Data.Members
		}
		rec.line("%s organizer=%s", label, v.Organizer)
		for _, m := range v.Members {
			var o struct{ ID string }
			_ = json.Unmarshal(m, &o)
			if ids[o.ID] {
				rec.line("  %s", stamp.ReplaceAllString(string(m), `"$1":"<T>"`))
			}
		}
	}
	res := mc.get("/api/team/members")
	rec.line("members -> %d", res.Status)
	members("members", res.Body)

	// ---- policy -------------------------------------------------------------
	// Whether an earlier test set the policy (its cleanup puts the default
	// back) shows only in updatedAt.
	pr := norm(mc.get("/api/team/policy"))
	pr.Body = regexp.MustCompile(`"updatedAt":null`).ReplaceAll(pr.Body, []byte(`"updatedAt":"<T>"`))
	pr.Header.Del("Content-Length")
	rec.resp("policy default", pr, true)
	c.put("/api/team/policy", raw(`{"mode":"topics","topics":["  Deploy ","deploy","",7,"中文","ÄBC"],"rate":{"perMember":2.9,"perChannel":0}}`)).Want(200)
	rec.resp("policy topics", norm(mc.get("/api/team/policy")), false)
	ctExec(t, db, `UPDATE team_policy SET data = ? WHERE id = 1`, `{"mode":"silent","topics":"x","rate":{"perMember":true,"perChannel":1e9},"extra":1}`)
	rec.resp("policy odd row", norm(mc.get("/api/team/policy")), false)
	ctExec(t, db, `UPDATE team_policy SET data = ? WHERE id = 1`, `{"mode":"nope","topics":[" A","a "," b"],"rate":5}`)
	rec.resp("policy bad mode", norm(mc.get("/api/team/policy")), false)
	ctExec(t, db, `UPDATE team_policy SET data = ? WHERE id = 1`, `not json`)
	rec.resp("policy bad json", norm(mc.get("/api/team/policy")), false)

	// ---- files --------------------------------------------------------------
	ch := c.post("/api/team/host/channels", map[string]any{"name": uniq("ct-hostgo")}).Want(200).Obj()
	chID := str(dig(ch, "channel", "threadId"))
	t.Cleanup(func() { c.del("/api/threads/" + esc(chID)) })
	gallery := filepath.Join(data, "gallery_cache")
	_ = os.MkdirAll(gallery, 0o755)
	team, private := uniq("ct-team")+" a.png", uniq("ct-private")+".png"
	rec.repl = append(rec.repl, team, "<TEAMFILE>", strings.ReplaceAll(team, " ", "%20"), "<TEAMFILE>", private, "<PRIVFILE>")
	for _, f := range []string{team, private, ".hidden-ct.png"} {
		if err := os.WriteFile(filepath.Join(gallery, f), []byte("\x89PNG ct "+f), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Remove(filepath.Join(gallery, f)) })
	}
	msgID := uniq("ct-hostgo-msg")
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		msgID, chID, `{"id":"`+msgID+`","role":"user","parts":[{"type":"file","url":"/api/gallery/cache/`+team+`"},{"type":"text","text":"/api/gallery/cache/.hidden-ct.png"}]}`, now, now, now)
	t.Cleanup(func() { db.Exec(`DELETE FROM chat_messages WHERE id = ?`, msgID) })
	for _, p := range []string{strings.ReplaceAll(team, " ", "%20"), private, ".hidden-ct.png", "a%2Fb.png", "nope.png", "%2e%2e"} {
		res := mc.get("/api/team/files/" + p)
		res.Header.Del("Etag")
		res.Header.Del("Last-Modified")
		if res.Status == 200 {
			rec.line("file %s -> 200 bytes-ok=%v", p, string(res.Body) == "\x89PNG ct "+team)
			rec.headers("  ", res.Header)
			continue
		}
		rec.resp("file "+p, res, true)
	}
	rec.resp("file unauth", lc.get("/api/team/files/"+strings.ReplaceAll(team, " ", "%20")), false)

	// ---- POST me ------------------------------------------------------------
	for _, b := range []string{`{"name":"  CT Ann Renamed  "}`, `{"name":"   ","avatar":"` + strings.Repeat("c", 64) + `"}`, `{"avatar":null}`, `{"avatar":"NOPE","name":5}`, `{}`} {
		mark := mws.mark()
		res := mc.post("/api/team/me", raw(b))
		mws.synced()
		frames := mws.rawSince(mark)
		rec.resp("post me "+b, norm(res), false)
		var name string
		var avatar sql.NullString
		_ = db.QueryRow(`SELECT name, avatar FROM team_members WHERE id = ?`, idA).Scan(&name, &avatar)
		var detail string
		_ = db.QueryRow(`SELECT detail FROM team_audit WHERE actor = ? AND action = 'member.profile' ORDER BY id DESC LIMIT 1`, idA).Scan(&detail)
		rec.line("  row name=%q avatar=%v audit=%s frames-before-answer=%d", name, avatar.String, detail, len(frames))
		for _, f := range frames {
			members("  frame", []byte(f))
		}
	}
	rec.resp("post me unauth", lc.post("/api/team/me", raw(`{"name":"x"}`)), true)

	// Revoked by the organizer: Go's auth sees the row.
	c.post("/api/team/host/members/"+esc(str(dig(a, "member", "id")))+"/revoke", nil).Want(200)
	rec.resp("me revoked", mc.get("/api/team/me"), false)
	rec.resp("post me revoked", mc.post("/api/team/me", raw(`{"name":"x"}`)), false)

	// ---- the catch-all --------------------------------------------------------
	for _, p := range []string{"/favicon.ico", "/x/y?z=1", "/api/team/nope", "/API", "/ws"} {
		rec.resp("get "+p, lc.get(p), true)
	}
	rec.resp("head /favicon.ico", lc.do(http.MethodHead, "/favicon.ico", nil), true)
	ping := lc.get("/api/team/ping")
	ping.Header.Del("Etag") // the team name is random
	rec.resp("ping", ping, true)

	goldenCompare(t, "team-hostgo.golden.txt", rec.lines)
}
