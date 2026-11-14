//go:build contract

package contract

import (
	"bytes"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// ctMail is an in-process IMAP + SMTP server on loopback (B15): the
// server under test polls its INBOX and sends through it, so the email
// runners and the send route run against a real wire protocol with no
// account or network outside this machine.
type ctMail struct {
	t        *testing.T
	IMAPPort int
	SMTPPort int
	User     string
	Pass     string
	user     *imapmemserver.User

	mu   sync.Mutex
	sent []ctSentMail
	auth []string // the SMTP AUTH mechanisms clients used
}

// ctSentMail is one message the SMTP side accepted.
type ctSentMail struct {
	From string
	To   []string
	Data string
}

func ctMailServer(t *testing.T) *ctMail {
	t.Helper()
	m := &ctMail{t: t, User: "ct-mail-user", Pass: "ct-mail-pass"}
	mem := imapmemserver.New()
	m.user = imapmemserver.NewUser(m.User, m.Pass)
	if err := m.user.Create("INBOX", nil); err != nil {
		t.Fatalf("imap mock: create INBOX: %v", err)
	}
	mem.AddUser(m.user)
	isrv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return ctIdleSession{mem.NewSession()}, nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIdle: {}},
		InsecureAuth: true,
		Logger:       ctDiscardLogger{},
	})
	il, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m.IMAPPort = il.Addr().(*net.TCPAddr).Port
	go isrv.Serve(il) //nolint:errcheck
	t.Cleanup(func() { isrv.Close() })

	ssrv := smtp.NewServer(smtp.BackendFunc(func(*smtp.Conn) (smtp.Session, error) { return &ctSMTPSession{m: m}, nil }))
	ssrv.Domain = "ct-mail.invalid"
	ssrv.AllowInsecureAuth = true
	ssrv.ReadTimeout = 30 * time.Second
	ssrv.WriteTimeout = 30 * time.Second
	sl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m.SMTPPort = sl.Addr().(*net.TCPAddr).Port
	go ssrv.Serve(sl) //nolint:errcheck
	t.Cleanup(func() { ssrv.Close() })
	return m
}

// ctIdleSession reports what arrived before IDLE began: imapmemserver's
// Idle only waits for the next update, so a message appended between the
// client's last command and its IDLE would otherwise wait for the next one.
type ctIdleSession struct{ imapserver.Session }

func (s ctIdleSession) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	if err := s.Poll(w, true); err != nil {
		return err
	}
	return s.Session.Idle(w, stop)
}

type ctDiscardLogger struct{}

func (ctDiscardLogger) Printf(string, ...any) {}

type ctLiteral struct {
	*bytes.Reader
	n int64
}

func (l ctLiteral) Size() int64 { return l.n }

// deliver appends raw (CRLF line ends) to the INBOX and returns its UID.
func (m *ctMail) deliver(raw string) uint32 {
	m.t.Helper()
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n")
	b := []byte(raw)
	d, err := m.user.Append("INBOX", ctLiteral{bytes.NewReader(b), int64(len(b))}, &imap.AppendOptions{})
	if err != nil {
		m.t.Fatalf("imap mock: append: %v", err)
	}
	return uint32(d.UID)
}

// account is the POST /api/email/accounts body for this mock.
func (m *ctMail) account(extra map[string]any) map[string]any {
	body := map[string]any{
		"email": uniq("ct") + "@ct-mail.invalid", "imapHost": "127.0.0.1", "imapPort": m.IMAPPort, "imapSecure": false,
		"smtpHost": "127.0.0.1", "smtpPort": m.SMTPPort, "smtpSecure": false,
		"username": m.User, "password": m.Pass, "enabled": false, "notify": false,
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

func (m *ctMail) sentMail() []ctSentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ctSentMail(nil), m.sent...)
}

func (m *ctMail) authMechs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.auth...)
}

type ctSMTPSession struct {
	m    *ctMail
	from string
	to   []string
}

func (s *ctSMTPSession) AuthMechanisms() []string { return []string{sasl.Plain} }

func (s *ctSMTPSession) Auth(mech string) (sasl.Server, error) {
	s.m.mu.Lock()
	s.m.auth = append(s.m.auth, mech)
	s.m.mu.Unlock()
	return sasl.NewPlainServer(func(identity, username, password string) error {
		if username != s.m.User || password != s.m.Pass {
			return &smtp.SMTPError{Code: 535, EnhancedCode: smtp.EnhancedCode{5, 7, 8}, Message: "Authentication failed"}
		}
		return nil
	}), nil
}

func (s *ctSMTPSession) Reset()        { s.from, s.to = "", nil }
func (s *ctSMTPSession) Logout() error { return nil }
func (s *ctSMTPSession) Mail(from string, _ *smtp.MailOptions) error {
	s.from = from
	return nil
}
func (s *ctSMTPSession) Rcpt(to string, _ *smtp.RcptOptions) error {
	s.to = append(s.to, to)
	return nil
}
func (s *ctSMTPSession) Data(r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.m.mu.Lock()
	s.m.sent = append(s.m.sent, ctSentMail{From: s.from, To: s.to, Data: string(b)})
	s.m.mu.Unlock()
	return nil
}
