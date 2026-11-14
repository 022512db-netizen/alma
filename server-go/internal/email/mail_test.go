package email

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// ---- an in-process IMAP + SMTP server on loopback ---------------------------

type mockMail struct {
	t                  *testing.T
	imapPort, smtpPort int
	user               *imapmemserver.User

	mu   sync.Mutex
	sent []string
}

const mockUser, mockPass = "mock-user", "mock-pass"

type idleSession struct{ imapserver.Session }

func (s idleSession) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	if err := s.Poll(w, true); err != nil {
		return err
	}
	return s.Session.Idle(w, stop)
}

type nopLogger struct{}

func (nopLogger) Printf(string, ...any) {}

func newMockMail(t *testing.T, idle bool) *mockMail {
	t.Helper()
	m := &mockMail{t: t}
	mem := imapmemserver.New()
	m.user = imapmemserver.NewUser(mockUser, mockPass)
	if err := m.user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(m.user)
	caps := imap.CapSet{imap.CapIMAP4rev1: {}}
	if idle {
		caps[imap.CapIdle] = struct{}{}
	}
	isrv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return idleSession{mem.NewSession()}, nil, nil
		},
		Caps:         caps,
		InsecureAuth: true,
		Logger:       nopLogger{},
	})
	il, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m.imapPort = il.Addr().(*net.TCPAddr).Port
	go isrv.Serve(il) //nolint:errcheck
	t.Cleanup(func() { isrv.Close() })

	ssrv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return &mockSMTP{m: m}, nil }))
	ssrv.Domain = "mock.invalid"
	ssrv.AllowInsecureAuth = true
	sl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m.smtpPort = sl.Addr().(*net.TCPAddr).Port
	go ssrv.Serve(sl) //nolint:errcheck
	t.Cleanup(func() { ssrv.Close() })
	return m
}

type literal struct {
	*bytes.Reader
	n int64
}

func (l literal) Size() int64 { return l.n }

func (m *mockMail) deliver(raw string) {
	m.t.Helper()
	b := []byte(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n"))
	if _, err := m.user.Append("INBOX", literal{bytes.NewReader(b), int64(len(b))}, &imap.AppendOptions{}); err != nil {
		m.t.Fatal(err)
	}
}

func (m *mockMail) sentMail() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.sent...)
}

type mockSMTP struct{ m *mockMail }

func (s *mockSMTP) AuthMechanisms() []string { return []string{sasl.Plain} }
func (s *mockSMTP) Auth(string) (sasl.Server, error) {
	return sasl.NewPlainServer(func(_, user, pass string) error {
		if user != mockUser || pass != mockPass {
			return &smtp.SMTPError{Code: 535, EnhancedCode: smtp.EnhancedCode{5, 7, 8}, Message: "Authentication failed"}
		}
		return nil
	}), nil
}
func (s *mockSMTP) Mail(string, *smtp.MailOptions) error { return nil }
func (s *mockSMTP) Rcpt(string, *smtp.RcptOptions) error { return nil }
func (s *mockSMTP) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.m.mu.Lock()
	s.m.sent = append(s.m.sent, string(b))
	s.m.mu.Unlock()
	return nil
}
func (s *mockSMTP) Reset()        {}
func (s *mockSMTP) Logout() error { return nil }

// ---- harness ------------------------------------------------------------------

type mailHarness struct {
	db   *sql.DB
	reg  *router.Registry
	mgr  *Manager
	mock *mockMail

	mu      sync.Mutex
	events  []event
	notifed []string
	parses  int
	parseFn func(path string) (json.RawMessage, error)
}

func newMailHarness(t *testing.T, idle bool) *mailHarness {
	h := &mailHarness{db: routetest.DB(t, schema), reg: router.New(""), mock: newMockMail(t, idle)}
	h.parseFn = func(path string) (json.RawMessage, error) {
		return json.RawMessage(`{"messageId":"<node@x>","subject":"from node","from":["N <n@x>"],"to":[],"cc":[],"date":null,"text":"node text","html":null,"attachments":[{"filename":"a.bin","contentType":"application/octet-stream","size":3,"content":"AAEC"}]}`), nil
	}
	record := func(_ context.Context, typ string, data any) error {
		h.mu.Lock()
		h.events = append(h.events, event{typ, string(jsonx.Marshal(data))})
		h.mu.Unlock()
		return nil
	}
	h.mgr = &Manager{
		DB:         func() *sql.DB { return h.db },
		DataDir:    t.TempDir(),
		ThreadSync: record,
		Parse: func(_ context.Context, path string) (json.RawMessage, error) {
			h.mu.Lock()
			h.parses++
			fn := h.parseFn
			h.mu.Unlock()
			return fn(path)
		},
		Notify: func(_ context.Context, name string, mails any) error {
			h.mu.Lock()
			h.notifed = append(h.notifed, name+" "+string(jsonx.Marshal(mails)))
			h.events = append(h.events, event{"(notify)", name})
			h.mu.Unlock()
			return nil
		},
	}
	t.Cleanup(h.mgr.StopAll)
	(&Service{DB: h.mgr.DB, ThreadSync: record, SyncRunners: h.mgr.Sync, Mail: h.mgr}).Register(h.reg)
	return h
}

func (h *mailHarness) addAccount(t *testing.T, id string, enabled bool, pass string) {
	exec(t, h.db, `INSERT INTO email_accounts (id, name, email, imap_host, imap_port, imap_secure, smtp_host, smtp_port, smtp_secure, username, password, enabled, notify, created_at, updated_at) VALUES (?, ?, ?, '127.0.0.1', ?, 0, '127.0.0.1', ?, 0, ?, ?, ?, 1, '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`,
		id, "Acct "+id, id+"@mock.invalid", h.mock.imapPort, h.mock.smtpPort, mockUser, pass, enabled)
}

func (h *mailHarness) takeEvents() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, e := range h.events {
		out = append(out, e.typ)
	}
	h.events = nil
	return out
}

func (h *mailHarness) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if fn() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

const plainMail = "From: Alice <alice@example.invalid>\nTo: bob@example.invalid\nSubject: hello\nMessage-ID: <p1@x>\nDate: Mon, 16 Feb 2026 10:00:00 +0000\n\nHello   Bob,\n\nbye\n"

// ---- runners -----------------------------------------------------------------

func TestCheckIngestsAndDedupes(t *testing.T) {
	h := newMailHarness(t, true)
	h.addAccount(t, "em_a", false, mockPass)
	h.mock.deliver("From: pre@x\nSubject: before\nMessage-ID: <pre@x>\n\nold\n")

	// First check: the cursor only, at the mailbox's end.
	if n, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil || n != 0 {
		t.Fatalf("first check: %d %v", n, err)
	}
	if got := h.count(t, `SELECT last_uid FROM email_accounts WHERE id = 'em_a'`); got != 1 {
		t.Fatalf("last_uid %d", got)
	}
	if ev := h.takeEvents(); fmt.Sprint(ev) != "[email_account_status]" {
		t.Fatalf("events %v", ev)
	}

	h.mock.deliver(plainMail)
	h.mock.deliver("From: x@x\nSubject: node\n\nbare LF goes to Node") // LF-only before CRLF conversion: still parsed in Go
	if n, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil || n != 2 {
		t.Fatalf("check: %d %v", n, err)
	}
	if ev := h.takeEvents(); fmt.Sprint(ev) != "[inbox_item_new inbox_item_new (notify) inbox_mail_batch email_account_status]" {
		t.Fatalf("events %v", ev)
	}
	var subj, from, to, snippet, body, date string
	if err := h.db.QueryRow(`SELECT subject, from_addr, to_addrs, snippet, body_text, date FROM inbox_items WHERE message_id = '<p1@x>'`).Scan(&subj, &from, &to, &snippet, &body, &date); err != nil {
		t.Fatal(err)
	}
	if subj != "hello" || from != "Alice <alice@example.invalid>" || to != `["bob@example.invalid"]` || snippet != "Hello Bob, bye" || body != "Hello   Bob,\n\nbye\n" || date != "2026-02-16T10:00:00.000Z" {
		t.Fatalf("row %q %q %q %q %q %q", subj, from, to, snippet, body, date)
	}
	// No Message-ID: uid-<uid>@<imap host>.
	if got := h.count(t, `SELECT COUNT(*) FROM inbox_items WHERE message_id = 'uid-3@127.0.0.1'`); got != 1 {
		t.Fatalf("synthetic message id rows: %d", got)
	}

	// The same Message-ID again: counted, not stored, no item event.
	h.mock.deliver(plainMail)
	if n, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil || n != 1 {
		t.Fatalf("dup check: %d %v", n, err)
	}
	if ev := h.takeEvents(); fmt.Sprint(ev) != "[email_account_status]" {
		t.Fatalf("dup events %v", ev)
	}
	if got := h.count(t, `SELECT COUNT(*) FROM inbox_items`); got != 2 {
		t.Fatalf("rows %d", got)
	}
}

func TestNodeParseAndRetry(t *testing.T) {
	h := newMailHarness(t, true)
	h.addAccount(t, "em_a", false, mockPass)
	h.mock.deliver("Subject: filler\n\nx\n")
	if _, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil {
		t.Fatal(err)
	}
	// gb2312 is outside parse.go's subset: Node parses it.
	gb := "From: a@x\nSubject: gb\nMessage-ID: <gb@x>\nContent-Type: text/plain; charset=gb2312\n\nhi\n"
	h.mock.deliver(gb)

	// Node unreachable: nothing stored, the cursor stays before the mail.
	h.parseFn = func(string) (json.RawMessage, error) { return nil, errors.New("connection refused") }
	if n, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil || n != 0 {
		t.Fatalf("unreachable: %d %v", n, err)
	}
	if got := h.count(t, `SELECT last_uid FROM email_accounts`); got != 1 {
		t.Fatalf("cursor moved to %d", got)
	}

	// Node back: the retry stores Node's fields and attachment.
	h.parseFn = func(path string) (json.RawMessage, error) {
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), "charset=gb2312") {
			return nil, fmt.Errorf("parse file: %v", err)
		}
		return json.RawMessage(`{"messageId":"<gb@x>","subject":"gb","from":["a@x"],"to":[],"cc":[],"date":null,"text":"hi\n","html":null,"attachments":[{"filename":"a/b.bin","contentType":null,"size":null,"content":"AAEC"}]}`), nil
	}
	if n, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil || n != 1 {
		t.Fatalf("retry: %d %v", n, err)
	}
	var atts string
	if err := h.db.QueryRow(`SELECT attachments FROM inbox_items WHERE message_id = '<gb@x>'`).Scan(&atts); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(h.mgr.DataDir, "email-attachments", "em_a", "2", "a_b.bin")
	want := string(jsonx.Marshal([]any{map[string]any{"filename": "a_b.bin", "path": p, "size": 3, "mime": "application/octet-stream"}}))
	var gotA, wantA any
	_ = json.Unmarshal([]byte(atts), &gotA)
	_ = json.Unmarshal([]byte(want), &wantA)
	if fmt.Sprint(gotA) != fmt.Sprint(wantA) {
		t.Fatalf("attachments %s, want %s", atts, want)
	}
	if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, []byte{0, 1, 2}) {
		t.Fatalf("file %v %v", b, err)
	}

	// A message Node cannot parse ({error}) is skipped and not counted.
	h.parseFn = func(string) (json.RawMessage, error) { return json.RawMessage(`{"error":"bad"}`), nil }
	h.mock.deliver(gb)
	if n, err := h.mgr.CheckNow(context.Background(), "em_a"); err != nil || n != 0 {
		t.Fatalf("parse error: %d %v", n, err)
	}
	if got := h.count(t, `SELECT last_uid FROM email_accounts`); got != 3 {
		t.Fatalf("cursor %d", got)
	}
}

func TestCheckBadPassword(t *testing.T) {
	h := newMailHarness(t, true)
	h.addAccount(t, "em_a", false, "wrong")
	if _, err := h.mgr.CheckNow(context.Background(), "em_a"); err == nil || err.Error() != "Command failed" {
		t.Fatalf("err %v", err)
	}
	w, _ := routetest.Do(t, h.reg, "POST", "/api/email/accounts/em_a/check", `{}`)
	if w.Code != 500 || strings.TrimSpace(w.Body.String()) != `{"error":"Command failed"}` {
		t.Fatalf("route %d %s", w.Code, w.Body)
	}
	if got := h.count(t, `SELECT COUNT(*) FROM email_accounts WHERE status = 'unknown'`); got != 1 {
		t.Fatal("status changed")
	}
}

func testRunner(t *testing.T, idle bool) {
	h := newMailHarness(t, idle)
	h.addAccount(t, "em_on", true, mockPass)
	// last_uid 0 is a first sync, which only sets the cursor: some mail
	// is there before the runner starts.
	h.mock.deliver("Subject: filler\n\nx\n")
	if err := h.mgr.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connected", func() bool {
		return h.count(t, `SELECT COUNT(*) FROM email_accounts WHERE status = 'connected' AND last_uid = 1`) == 1
	})
	time.Sleep(200 * time.Millisecond)
	h.mock.deliver(plainMail)
	if idle {
		waitFor(t, "IDLE ingest", func() bool { return h.count(t, `SELECT COUNT(*) FROM inbox_items`) == 1 })
	} else {
		// Without IDLE the runner NOOPs every two minutes; a manual check
		// goes through its live connection.
		if n, err := h.mgr.CheckNow(context.Background(), "em_on"); err != nil || n != 1 {
			t.Fatalf("check: %d %v", n, err)
		}
	}
	// A check while connected runs on the live connection.
	h.mock.deliver(strings.Replace(plainMail, "<p1@x>", "<p2@x>", 1))
	if _, err := h.mgr.CheckNow(context.Background(), "em_on"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "second", func() bool { return h.count(t, `SELECT COUNT(*) FROM inbox_items`) == 2 })

	// Disabled: the runner stops and later mail stays on the server.
	exec(t, h.db, `UPDATE email_accounts SET enabled = 0`)
	if err := h.mgr.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	h.mock.deliver(strings.Replace(plainMail, "<p1@x>", "<p3@x>", 1))
	time.Sleep(time.Second)
	if got := h.count(t, `SELECT COUNT(*) FROM inbox_items`); got != 2 {
		t.Fatalf("rows after disable: %d", got)
	}
}

func TestRunnerIdle(t *testing.T)   { testRunner(t, true) }
func TestRunnerNoIdle(t *testing.T) { testRunner(t, false) }

func TestServeNode(t *testing.T) {
	h := newMailHarness(t, true)
	h.addAccount(t, "em_a", false, "wrong")
	do := func(body string) (int, string) {
		w := httptest.NewRecorder()
		h.mgr.ServeNode(w, httptest.NewRequest("POST", NodeBridgePath, strings.NewReader(body)))
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if c, b := do(`{"op":"sync"}`); c != 200 || b != `{}` {
		t.Fatalf("sync %d %s", c, b)
	}
	if c, b := do(`{"op":"check","accountId":"em_a"}`); c != 200 || b != `{"error":"Command failed"}` {
		t.Fatalf("check %d %s", c, b)
	}
	if c, _ := do(`{"op":"compose"}`); c != 400 {
		t.Fatalf("unknown op %d", c)
	}
}

// ---- routes ------------------------------------------------------------------

func TestTestAccountRoute(t *testing.T) {
	h := newMailHarness(t, true)
	body := func(pass string) string {
		return fmt.Sprintf(`{"imapHost":"127.0.0.1","imapPort":%d,"imapSecure":false,"smtpHost":"127.0.0.1","smtpPort":%d,"smtpSecure":false,"username":%q,"password":%q}`, h.mock.imapPort, h.mock.smtpPort, mockUser, pass)
	}
	cases := []struct{ body, want string }{
		{body(mockPass), `{"imap":true,"smtp":true}`},
		{body("wrong"), `{"imap":false,"smtp":false,"error":"IMAP: Command failed; SMTP: Invalid login: 535 5.7.8 Authentication failed"}`},
		{body(""), `{"imap":false,"smtp":false,"error":"IMAP: No password configured; SMTP: Missing credentials for \"PLAIN\""}`},
	}
	for _, c := range cases {
		if got := marshal(routetest.Want(t, h.reg, "POST", "/api/email/accounts/test", c.body, 200)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.body, got, c.want)
		}
	}
	// A stored account's password fills in.
	h.addAccount(t, "em_a", false, mockPass)
	got := marshal(routetest.Want(t, h.reg, "POST", "/api/email/accounts/test", fmt.Sprintf(`{"accountId":"em_a","imapHost":"127.0.0.1","imapPort":%d,"imapSecure":false,"smtpHost":"127.0.0.1","smtpPort":%d,"smtpSecure":false}`, h.mock.imapPort, h.mock.smtpPort), 200))
	if got != `{"imap":true,"smtp":true}` {
		t.Errorf("byid: %s", got)
	}
	// Refused connections are worded as Node's.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	got = marshal(routetest.Want(t, h.reg, "POST", "/api/email/accounts/test", fmt.Sprintf(`{"imapHost":"127.0.0.1","imapPort":%d,"imapSecure":false,"smtpHost":"127.0.0.1","smtpPort":%d,"smtpSecure":false,"username":"u","password":"p"}`, port, port), 200))
	if want := fmt.Sprintf(`{"imap":false,"smtp":false,"error":"IMAP: connect ECONNREFUSED 127.0.0.1:%d; SMTP: connect ECONNREFUSED 127.0.0.1:%d"}`, port, port); got != want {
		t.Errorf("closed: %s", got)
	}
	// TLS against a plain server: OpenSSL's words, left to Node.
	if _, err := routetest.Do(t, h.reg, "POST", "/api/email/accounts/test", fmt.Sprintf(`{"imapHost":"127.0.0.1","imapPort":%d,"smtpHost":"127.0.0.1","smtpPort":%d,"username":"u","password":"p"}`, h.mock.imapPort, h.mock.smtpPort)); err != httpx.ErrDefer {
		t.Error("tls on plain: want a defer")
	}
	// An object where a string goes: String() would run its toString.
	if _, err := routetest.Do(t, h.reg, "POST", "/api/email/accounts/test", `{"imapHost":{"a":1}}`); err != httpx.ErrDefer {
		t.Error("object host: want a defer")
	}
}

var reMsgID = regexp.MustCompile(`<[0-9a-f-]{36}@mock\.invalid>`)

func TestSendRoute(t *testing.T) {
	h := newMailHarness(t, true)
	h.addAccount(t, "em_a", false, mockPass)
	item(t, h.db, "mail_1", "em_a", "pending", "2026-01-01T00:00:00.000Z", map[string]any{"message_id": "<orig@x>"})
	if got := marshal(routetest.Want(t, h.reg, "POST", "/api/email/inbox/mail_1/send", `{}`, 400)); got != `{"error":"No draft on this item — create one first"}` {
		t.Fatalf("no draft: %s", got)
	}
	if got := marshal(routetest.Want(t, h.reg, "POST", "/api/email/inbox/nope/send", `{}`, 404)); got != `{"error":"Inbox item not found"}` {
		t.Fatalf("missing: %s", got)
	}
	exec(t, h.db, `UPDATE inbox_items SET draft = ?`, `{"to":["Bob B <bob@example.invalid>","carol@example.invalid"],"cc":["dan@example.invalid"],"subject":"Re: hi","body":"ascii body","inReplyTo":null}`)
	h.takeEvents()
	o := routetest.Obj(t, h.reg, "POST", "/api/email/inbox/mail_1/send", `{}`, 200)
	id, _ := o.Val("messageId").(string)
	if !reMsgID.MatchString(id) || marshal(o) != `{"id":"mail_1","sent":true,"messageId":"`+id+`"}` {
		t.Fatalf("send: %s", marshal(o))
	}
	sent := h.mock.sentMail()
	if len(sent) != 1 {
		t.Fatalf("sent %d", len(sent))
	}
	got := regexp.MustCompile(`(?m)^Date: .*\r$`).ReplaceAllString(sent[0], "Date: D\r")
	want := "From: em_a@mock.invalid\r\nTo: Bob B <bob@example.invalid>, carol@example.invalid\r\nCc: dan@example.invalid\r\nIn-Reply-To: <orig@x>\r\nReferences: <orig@x>\r\nSubject: Re: hi\r\nMessage-ID: " + id + "\r\nContent-Transfer-Encoding: 7bit\r\nDate: D\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nascii body\r\n"
	if got != want {
		t.Fatalf("data:\n%q\nwant\n%q", got, want)
	}
	var status string
	var sentAt sql.NullString
	if err := h.db.QueryRow(`SELECT status, sent_at FROM inbox_items WHERE id = 'mail_1'`).Scan(&status, &sentAt); err != nil || status != "done" || !sentAt.Valid {
		t.Fatalf("row %s %v %v", status, sentAt, err)
	}
	if ev := h.takeEvents(); fmt.Sprint(ev) != "[inbox_item_updated]" {
		t.Fatalf("events %v", ev)
	}

	// A refused login: nodemailer's words, nothing written.
	exec(t, h.db, `UPDATE email_accounts SET password = 'wrong'`)
	exec(t, h.db, `UPDATE inbox_items SET status = 'pending', sent_at = NULL`)
	if got := marshal(routetest.Want(t, h.reg, "POST", "/api/email/inbox/mail_1/send", `{}`, 500)); got != `{"error":"Invalid login: 535 5.7.8 Authentication failed"}` {
		t.Fatalf("badpass: %s", got)
	}
	if got := h.count(t, `SELECT COUNT(*) FROM inbox_items WHERE status = 'pending'`); got != 1 {
		t.Fatal("row written after a failed send")
	}
	// The account gone: Node's error.
	exec(t, h.db, `DELETE FROM email_accounts`)
	if got := marshal(routetest.Want(t, h.reg, "POST", "/api/email/inbox/mail_1/send", `{}`, 500)); got != `{"error":"Email account not found"}` {
		t.Fatalf("no account: %s", got)
	}
}

// ---- compose -----------------------------------------------------------------

func TestComposeMatchesNodemailer(t *testing.T) {
	now := time.Date(2026, 11, 9, 10, 52, 14, 0, time.UTC)
	c, ok := compose(outMail{
		From: "me@mock.invalid", To: []string{"Bob B <bob@example.invalid>", "carol@example.invalid"}, Cc: []string{"dan@example.invalid"},
		Subject: "Re: Résumé — 你好", Text: "Merci beaucoup — 谢谢.\nLine two that is quite long and goes on and on and on and on and on and on and on and on and on and on past seventy-eight columns.",
		InReplyTo: "<plain-1@example.invalid>",
	}, now)
	if !ok {
		t.Fatal("not composed")
	}
	// Recorded from nodemailer 6 (contract/testdata/email-b15.golden.txt).
	want := "From: me@mock.invalid\r\nTo: Bob B <bob@example.invalid>, carol@example.invalid\r\nCc: dan@example.invalid\r\nIn-Reply-To: <plain-1@example.invalid>\r\nReferences: <plain-1@example.invalid>\r\n" +
		"Subject: =?UTF-8?Q?Re=3A_R=C3=A9sum=C3=A9_=E2=80=94_?=\r\n =?UTF-8?Q?=E4=BD=A0=E5=A5=BD?=\r\nMessage-ID: " + c.MessageID + "\r\nContent-Transfer-Encoding: quoted-printable\r\nDate: Mon, 09 Nov 2026 10:52:14 +0000\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" +
		"Merci beaucoup =E2=80=94 =E8=B0=A2=E8=B0=A2.\r\nLine two that is quite long =\r\nand goes on and on and on and on and on and on and on and on and on and on =\r\npast seventy-eight columns.\r\n"
	// Raw keeps the text's bare LF; the SMTP client's dot-writer sends it
	// as CRLF, which is what the contract test compares.
	if strings.ReplaceAll(string(c.Raw), "\r\n", "\n") != strings.ReplaceAll(want, "\r\n", "\n") {
		t.Fatalf("raw:\n%q\nwant\n%q", c.Raw, want)
	}
	if c.From != "me@mock.invalid" || fmt.Sprint(c.To) != "[bob@example.invalid carol@example.invalid dan@example.invalid]" {
		t.Fatalf("envelope %s %v", c.From, c.To)
	}
	if !regexp.MustCompile(`^<[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}@mock\.invalid>$`).MatchString(c.MessageID) {
		t.Fatalf("message id %s", c.MessageID)
	}
}

// ---- parse -------------------------------------------------------------------

func crlf(s string) []byte { return []byte(strings.ReplaceAll(s, "\n", "\r\n")) }

func TestParseSubset(t *testing.T) {
	p, ok := parseMail(crlf("From: \"Ann A\" <ann@x>\nTo: b@x, =?UTF-8?B?5L2g5aW9?= <c@x>\nSubject: =?UTF-8?Q?caf=C3=A9?= time\nMessage-ID: abc@x\nDate: Tue, 3 Nov 2026 10:00 +0100\nMIME-Version: 1.0\nContent-Type: multipart/alternative; boundary=\"b\"\n\n--b\nContent-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: quoted-printable\n\ncaf=C3=A9\n--b\nContent-Type: text/html; charset=utf-8\n\n<p>caf\xc3\xa9</p>\n--b--\n"))
	if !ok {
		t.Fatal("alternative: not in the subset")
	}
	got := marshal(map[string]any{"messageId": *p.MessageID, "subject": *p.Subject, "from": toAny(p.From), "to": toAny(p.To), "cc": toAny(p.Cc), "date": *p.Date, "text": p.Text, "html": *p.HTML})
	want := `{"cc":[],"date":"2026-11-03T09:00:00.000Z","from":["Ann A <ann@x>"],"html":"<p>café</p>","messageId":"<abc@x>","subject":"café time","text":"café","to":["b@x","你好 <c@x>"]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for name, raw := range map[string]string{
		"bare LF":         "Subject: x\n\nbody\n",
		"gb2312":          "Subject: x\r\nContent-Type: text/plain; charset=gb2312\r\n\r\nbody\r\n",
		"flowed":          "Subject: x\r\nContent-Type: text/plain; format=flowed\r\n\r\nbody\r\n",
		"two words":       "Subject: =?UTF-8?Q?a?= =?UTF-8?Q?b?=\r\n\r\nbody\r\n",
		"latin1 word":     "Subject: =?ISO-8859-1?Q?caf=E9?=\r\n\r\nbody\r\n",
		"repeated header": "Subject: a\r\nSubject: b\r\n\r\nbody\r\n",
		"bad date":        "Subject: a\r\nDate: someday\r\n\r\nbody\r\n",
		"rfc2231":         "Subject: a\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nx\r\n--b\r\nContent-Type: image/png\r\nContent-Disposition: attachment; filename*=UTF-8''%E6%8A%A5.png\r\nContent-Transfer-Encoding: base64\r\n\r\nAAEC\r\n--b--\r\n",
		"octet-stream":    "Subject: a\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nx\r\n--b\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=a.bin\r\nContent-Transfer-Encoding: base64\r\n\r\nAAEC\r\n--b--\r\n",
	} {
		if _, ok := parseMail([]byte(raw)); ok {
			t.Errorf("%s: parsed in Go, want Node", name)
		}
	}
	// An attachment inside the subset.
	p, ok = parseMail([]byte("Subject: a\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nx\r\n--b\r\nContent-Type: image/png\r\nContent-Disposition: attachment; filename=logo.png\r\nContent-Transfer-Encoding: base64\r\n\r\nAAEC\r\n--b--\r\n"))
	if !ok || len(p.Attachments) != 1 || *p.Attachments[0].Filename != "logo.png" || !bytes.Equal(p.Attachments[0].Content, []byte{0, 1, 2}) {
		t.Fatalf("attachment: %v %+v", ok, p)
	}
}

func TestJSStrings(t *testing.T) {
	if got := jsSlice("a😀b", 2); got != "a\uFFFD" {
		t.Errorf("split pair: %q", got)
	}
	if got := jsSlice("héllo", 3); got != "hél" {
		t.Errorf("bmp: %q", got)
	}
	if got := collapseJSSpace(" a \t\n b\u00a0\u2003c  "); got != " a b c " {
		t.Errorf("collapse: %q", got)
	}
}
