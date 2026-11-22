//go:build contract

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// B15: the email channel against an in-process IMAP + SMTP server
// (ct_helpers_mail_test.go). Node and Go must leave the same rows, files,
// broadcasts, route answers and SMTP transactions; the transcript of the
// flow, with ids, times and ports normalized, is compared with
// testdata/email-b15.golden.txt, recorded from Node.

var ctEmailNorm = []struct {
	re  *regexp.Regexp
	rep string
}{
	{regexp.MustCompile(`\bem_[a-z0-9]{1,8}\b`), "EM"},
	{regexp.MustCompile(`\bmail_[a-z0-9]{1,10}\b`), "MAIL"},
	{regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`), "TS"},
	{regexp.MustCompile(`ct-[0-9a-f]{10}@`), "CT@"},
	{regexp.MustCompile(`127\.0\.0\.1:\d+`), "127.0.0.1:P"},
	{regexp.MustCompile(`"(imap|smtp)Port":\d+`), `"${1}Port":P`},
	{regexp.MustCompile(`<[0-9a-f-]{36}@`), "<UUID@"},
	{regexp.MustCompile(`(?m)^Date: .*$`), "Date: D"},
}

func ctEmailNormalize(s string) string {
	if d := os.Getenv("ALMA_CT_DATA"); d != "" {
		s = strings.ReplaceAll(s, d, "DATA")
		if r, err := filepath.EvalSymlinks(d); err == nil {
			s = strings.ReplaceAll(s, r, "DATA")
		}
	}
	for _, n := range ctEmailNorm {
		s = n.re.ReplaceAllString(s, n.rep)
	}
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func TestEmailB15MailFlow(t *testing.T) {
	c := newClient(t)
	m := ctMailServer(t)
	ws := wsDial(t, "/ws/threads")
	var lines []string
	rec := func(what string, v any) {
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case []byte:
			s = string(x)
		default:
			b, _ := json.Marshal(v)
			s = string(b)
		}
		lines = append(lines, ctEmailNormalize(what+": "+s))
	}
	emailEvents := func(mark int) []map[string]any {
		var out []map[string]any
		for _, x := range ws.since(mark) {
			switch str(x["type"]) {
			case "email_account_status", "inbox_item_new", "inbox_mail_batch", "inbox_item_updated":
				delete(x, "timestamp")
				out = append(out, x)
			}
		}
		return out
	}
	// waitEvents waits (up to 10s, or within) for n email events after mark, then a
	// moment for any extra one; the golden holds what arrived.
	waitEvents := func(mark, n int, within ...time.Duration) []map[string]any {
		limit := 10 * time.Second
		if len(within) > 0 {
			limit = within[0]
		}
		for deadline := time.Now().Add(limit); len(emailEvents(mark)) < n && time.Now().Before(deadline); {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		return emailEvents(mark)
	}
	acctOf := func(id string) map[string]any {
		for _, x := range c.get("/api/email/accounts").Want(200).Arr() {
			if str(dig(x, "id")) == id {
				return x.(map[string]any)
			}
		}
		return nil
	}
	check := func(id string) string {
		r := c.post("/api/email/accounts/"+esc(id)+"/check", map[string]any{})
		return fmt.Sprintf("%d %s", r.Status, r.Body)
	}

	a := c.post("/api/email/accounts", m.account(map[string]any{"notify": true})).Want(200).Obj()
	id := str(a["id"])
	t.Cleanup(func() { c.del("/api/email/accounts/" + esc(id)) })

	// A first check only records where the mailbox stands.
	m.deliver("From: pre@example.invalid\nSubject: before\nMessage-ID: <pre@x>\n\nold\n")
	mk := ws.mark()
	rec("first check", check(id))
	rec("first check events", waitEvents(mk, 1))
	rec("account after first check", acctOf(id))

	// The corpus: every message becomes an item, with its files.
	for _, msg := range ctMailCorpus {
		m.deliver(msg.raw)
	}
	mk = ws.mark()
	rec("corpus check", check(id))
	rec("corpus events", waitEvents(mk, len(ctMailCorpus)+2))
	rec("account after corpus", acctOf(id))
	list := c.get("/api/email/inbox?limit=100&accountId=" + esc(id)).Want(200)
	// One check stores the whole corpus within a few milliseconds, so
	// created_at ties (and their order under ORDER BY created_at DESC) vary
	// run to run; the transcript lists the items by Message-ID instead.
	listBody, listArr := ctEmailSortItems(t, string(list.Body))
	rec("inbox list", listBody)
	var firstID string
	for _, x := range listArr {
		iid := str(dig(x, "id"))
		firstID = iid
		d := c.get("/api/email/inbox/" + esc(iid)).Want(200)
		rec("item", d.Body)
		for _, att := range d.Obj()["attachments"].([]any) {
			p := str(dig(att, "path"))
			b, err := os.ReadFile(p)
			rec("file "+p, fmt.Sprintf("%q %v", b, err))
		}
	}

	// The same Message-ID again: counted, not stored.
	m.deliver(ctMailCorpus[0].raw)
	mk = ws.mark()
	rec("dup check", check(id))
	rec("dup events", waitEvents(mk, 1))

	// The connectivity test.
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"ok", map[string]any{"imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": false, "smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": false, "username": m.User, "password": m.Pass}},
		{"badpass", map[string]any{"imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": false, "smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": false, "username": m.User, "password": "wrong"}},
		{"emptypass", map[string]any{"imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": false, "smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": false, "username": m.User, "password": ""}},
		{"closed", map[string]any{"imapHost": "127.0.0.1", "imapPort": ctClosedPort(t), "imapSecure": false, "smtpHost": "127.0.0.1", "smtpPort": ctClosedPort(t), "smtpSecure": false, "username": "u", "password": "p"}},
		{"nohost", map[string]any{"imapHost": "no-such-host.invalid", "imapPort": 993, "smtpHost": "no-such-host.invalid", "smtpPort": 465, "username": "u", "password": "p"}},
		{"slashuser", map[string]any{"imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": false, "smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": false, "username": "dom\\user", "password": "p"}},
		{"byid", map[string]any{"accountId": id, "imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": false, "smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": false}},
		{"numeric", map[string]any{"imapHost": "127.0.0.1", "imapPort": fmt.Sprint(m.IMAPPort), "smtpHost": "127.0.0.1", "smtpPort": fmt.Sprint(m.SMTPPort), "imapSecure": false, "smtpSecure": false, "username": m.User, "password": m.Pass}},
	} {
		r := c.post("/api/email/accounts/test", tc.body)
		rec("test "+tc.name, fmt.Sprintf("%d %s", r.Status, r.Body))
	}
	// Answers that depend on the resolver and OpenSSL (Go leaves both to
	// Node): checked loosely.
	// An empty host: macOS's resolver leaves IMAP's message empty, Linux's
	// connects to 127.0.0.1:993 and is refused.
	r := c.post("/api/email/accounts/test", map[string]any{}).Want(200).Obj()
	if e := str(r["error"]); r["imap"] != false || r["smtp"] != false || !strings.HasPrefix(e, "IMAP: ") || !strings.Contains(e, "; SMTP: connect ECONNREFUSED ") {
		t.Errorf("test empty: %v", r)
	}
	r = c.post("/api/email/accounts/test", map[string]any{"imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": true, "smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": true, "username": m.User, "password": m.Pass}).Want(200).Obj()
	if e := str(r["error"]); r["imap"] != false || r["smtp"] != false || !strings.HasPrefix(e, "IMAP: ") || !strings.Contains(e, "; SMTP: ") {
		t.Errorf("test tlsOnPlain: %v", r)
	}
	rec("auth mechs", m.authMechs())

	// A check that cannot log in.
	bad := c.post("/api/email/accounts", m.account(map[string]any{"password": "wrong"})).Want(200).Obj()
	t.Cleanup(func() { c.del("/api/email/accounts/" + esc(str(bad["id"]))) })
	rec("check badpass", check(str(bad["id"])))
	rec("badpass account", acctOf(str(bad["id"])))

	// Send: headers, encoding, envelope, row and broadcast. The draft's own
	// inbox_item_updated is waited out first: in the go modes it can land
	// after the PUT answers, among the send's events.
	mk = ws.mark()
	c.put("/api/email/inbox/"+esc(firstID)+"/draft", map[string]any{"to": "Bob B <bob@example.invalid>; carol@example.invalid", "cc": []any{"dan@example.invalid"}, "subject": "Re: Résumé — 你好", "body": "Merci beaucoup — 谢谢.\nLine two that is quite long and goes on and on and on and on and on and on and on and on and on and on past seventy-eight columns."}).Want(200)
	waitEvents(mk, 1)
	mk = ws.mark()
	r2 := c.post("/api/email/inbox/"+esc(firstID)+"/send", map[string]any{})
	rec("send", fmt.Sprintf("%d %s", r2.Status, r2.Body))
	rec("send events", waitEvents(mk, 1))
	sent := m.sentMail()
	if len(sent) != 1 {
		t.Fatalf("sent %d mails", len(sent))
	}
	rec("sent envelope", map[string]any{"from": sent[0].From, "to": sent[0].To})
	rec("sent data", string(sent[0].Data))
	rec("item after send", c.get("/api/email/inbox/"+esc(firstID)).Body)

	c.put("/api/email/inbox/"+esc(firstID)+"/draft", map[string]any{"to": []any{"bob@example.invalid"}, "subject": "Plain", "body": "ascii body", "inReplyTo": ""}).Want(200)
	r2 = c.post("/api/email/inbox/"+esc(firstID)+"/send", map[string]any{})
	rec("send2", fmt.Sprintf("%d %s", r2.Status, r2.Body))
	if s := m.sentMail(); len(s) == 2 {
		rec("sent2 data", string(s[1].Data))
	} else {
		t.Errorf("sent %d mails", len(s))
	}

	c.put("/api/email/accounts/"+esc(id), map[string]any{"password": "wrong"}).Want(200)
	r2 = c.post("/api/email/inbox/"+esc(firstID)+"/send", map[string]any{})
	rec("send badpass", fmt.Sprintf("%d %s", r2.Status, r2.Body))
	c.put("/api/email/accounts/"+esc(id), map[string]any{"password": m.Pass}).Want(200)

	r2 = c.post("/api/email/inbox/no-such-item/send", map[string]any{})
	rec("send missing", fmt.Sprintf("%d %s", r2.Status, r2.Body))
	r2 = c.post("/api/email/inbox/"+esc(listArr[0].(map[string]any)["id"].(string))+"/send", map[string]any{})
	rec("send no draft", fmt.Sprintf("%d %s", r2.Status, r2.Body))

	// An enabled account: the runner connects and IDLE delivers new mail.
	mk = ws.mark()
	on := c.post("/api/email/accounts", m.account(map[string]any{"enabled": true, "notify": true})).Want(200).Obj()
	onID := str(on["id"])
	t.Cleanup(func() { c.del("/api/email/accounts/" + esc(onID)) })
	eventually(t, 20*time.Second, "runner connected", func() bool { return str(acctOf(onID)["status"]) == "connected" })
	time.Sleep(time.Second)
	m.deliver("From: Idle Sender <idle@example.invalid>\nTo: bob@example.invalid\nSubject: via idle\nMessage-ID: <idle-1@x>\nDate: Mon, 16 Feb 2026 10:00:00 +0000\n\nidle body\n")
	// imapflow enters IDLE after 15s without a command (AUTO_IDLE_DELAY),
	// Go's runner at once: the mail arrives within 15s in Node, sooner in Go.
	rec("idle events", waitEvents(mk, 3, 30*time.Second))
	rec("idle account", acctOf(onID))
	rec("idle inbox", c.get("/api/email/inbox?accountId="+esc(onID)).Body)

	// Disabling the account stops its runner: later mail stays on the server.
	c.put("/api/email/accounts/"+esc(onID), map[string]any{"enabled": false}).Want(200)
	time.Sleep(time.Second)
	m.deliver("From: late@example.invalid\nSubject: after disable\nMessage-ID: <late-1@x>\n\nlate\n")
	time.Sleep(2 * time.Second)
	rec("after disable inbox count", fmt.Sprint(len(c.get("/api/email/inbox?accountId="+esc(onID)).Arr())))

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "email-b15.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		_ = os.WriteFile(golden, []byte(got), 0o644)
	}
	want, _ := os.ReadFile(golden)
	if got == string(want) {
		return
	}
	wl := strings.Split(string(want), "\n")
	gl := strings.Split(got, "\n")
	for i := 0; i < len(gl) || i < len(wl); i++ {
		var g, w string
		if i < len(gl) {
			g = gl[i]
		}
		if i < len(wl) {
			w = wl[i]
		}
		if g != w {
			t.Errorf("line %d:\n got %.2000s\nwant %.2000s", i+1, g, w)
			break
		}
	}
	t.Fatalf("differs from %s; got:\n%s", golden, got)
}

// ctEmailSortItems orders an inbox list body by (messageId, subject),
// keeping each element's bytes as the server wrote them.
func ctEmailSortItems(t *testing.T, body string) (string, []any) {
	t.Helper()
	var raws []json.RawMessage
	if err := json.Unmarshal([]byte(body), &raws); err != nil {
		t.Fatalf("inbox list: %v", err)
	}
	key := func(r json.RawMessage) string {
		var v struct {
			MessageID *string `json:"messageId"`
			Subject   *string `json:"subject"`
		}
		_ = json.Unmarshal(r, &v)
		k := "\x00"
		if v.MessageID != nil {
			k = *v.MessageID
		}
		if v.Subject != nil {
			k += "\x00" + *v.Subject
		}
		return k
	}
	sort.SliceStable(raws, func(i, j int) bool { return key(raws[i]) < key(raws[j]) })
	parts := make([]string, len(raws))
	arr := make([]any, len(raws))
	for i, r := range raws {
		parts[i] = string(r)
		var v any
		_ = json.Unmarshal(r, &v)
		arr[i] = v
	}
	return "[" + strings.Join(parts, ",") + "]", arr
}
