package email

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// This file is EmailChannelManager and EmailAccountRunner
// (electron/channels/email-manager.ts) for when the Go server owns the
// email group: one runner per enabled account keeps an IMAP connection on
// INBOX (IDLE, a safety poll every five minutes, reconnects backing off
// from 15 s to 5 min), and every new message becomes an inbox_items row
// with Node's fields. Node's runners are off then (ALMA_GO_EMAIL_URL, see
// server.ts): its emailChannelManager forwards syncRunners() and
// checkNow() here through NodeBridgePath.
//
// What still runs in Node, through the bridge: mailparser for a message
// outside parse.go's subset (Parse), and the desktop notification (Notify,
// which needs Electron's notifications panel and the Settings window).

// NodeBridgePath is where Node's emailChannelManager reaches the runners.
const NodeBridgePath = "/__alma_go/email-node"

const (
	reconnectBase = 15 * time.Second
	reconnectMax  = 5 * time.Minute
	safetyPoll    = 5 * time.Minute
	maxBodyChars  = 200_000
	snippetChars  = 300
)

// Manager is the emailChannelManager of the Go server.
type Manager struct {
	DB      func() *sql.DB
	DataDir string // app.getPath('userData')
	// ThreadSync is the broadcast on /ws/threads.
	ThreadSync func(ctx context.Context, typ string, data any) error
	// Parse runs mailparser in Node on the raw message at path (see
	// nodebridge.EmailParse).
	Parse func(ctx context.Context, path string) (json.RawMessage, error)
	// Notify is Node's notifyNewMail.
	Notify func(ctx context.Context, accountName string, mails any) error

	mu      sync.Mutex
	runners map[string]*runner
	closed  bool
	wg      sync.WaitGroup
}

// account is the email_accounts row a runner reads.
type account struct {
	ID, Name, ImapHost, Username, Password string
	ImapPort                               int
	ImapSecure, Enabled, Notify            bool
	LastUID                                uint32
	UIDValidity                            string // "" is NULL (Node only tests it for truthiness)
}

func (m *Manager) db() (*sql.DB, error) {
	if m.DB == nil || m.DB() == nil {
		return nil, errors.New("email: database not open")
	}
	return m.DB(), nil
}

func (m *Manager) account(ctx context.Context, id string) (*account, error) {
	db, err := m.db()
	if err != nil {
		return nil, err
	}
	o, err := accountsTable.One(db, `WHERE "id" = ?`, id)
	if err != nil || o == nil {
		return nil, err
	}
	str := func(k string) string { s, _ := o.Val(k).(string); return s }
	num := func(k string) float64 { f, _ := o.Val(k).(float64); return f }
	flag := func(k string) bool { b, _ := o.Val(k).(bool); return b }
	a := &account{
		ID: id, Name: str("name"), ImapHost: str("imapHost"), Username: str("username"), Password: str("password"),
		ImapPort: int(num("imapPort")), ImapSecure: flag("imapSecure"), Enabled: flag("enabled"), Notify: flag("notify"),
		UIDValidity: str("uidValidity"),
	}
	if n := num("lastUid"); n > 0 && n <= 1<<32-1 {
		a.LastUID = uint32(n)
	}
	return a, nil
}

func (a *account) imap() imapConfig {
	return imapConfig{Host: a.ImapHost, Port: a.ImapPort, Secure: a.ImapSecure, User: a.Username, Pass: a.Password}
}

// updateAccount is databaseService.updateEmailAccount(id, set) for the
// runner's columns; updated_at is set too.
func (m *Manager) updateAccount(ctx context.Context, id string, set [][2]any) error {
	db, err := m.db()
	if err != nil {
		return err
	}
	var cols []string
	var args []any
	for _, kv := range set {
		cols = append(cols, `"`+kv[0].(string)+`" = ?`)
		args = append(args, kv[1])
	}
	cols = append(cols, `"updated_at" = ?`)
	args = append(args, dbrow.Now(), id)
	_, err = db.ExecContext(ctx, `UPDATE "email_accounts" SET `+strings.Join(cols, ", ")+` WHERE "id" = ?`, args...)
	return err
}

func (m *Manager) broadcast(ctx context.Context, typ string, data any) {
	if m.ThreadSync == nil {
		return
	}
	if err := m.ThreadSync(ctx, typ, data); err != nil {
		log.Printf("[email] broadcast %s: %v", typ, err)
	}
}

// setStatus is EmailAccountRunner.setStatus: the row, then the broadcast.
func (m *Manager) setStatus(ctx context.Context, id, status string, msg *string) {
	var e any
	if msg != nil {
		e = *msg
	}
	if err := m.updateAccount(ctx, id, [][2]any{{"status", status}, {"status_error", e}, {"last_checked_at", dbrow.Now()}}); err != nil {
		log.Printf("[email] status of %s: %v", id, err)
	}
	d := jsonx.NewObject()
	d.Set("accountId", id)
	d.Set("status", status)
	d.Set("error", e)
	m.broadcast(ctx, "email_account_status", d)
}

// ---- ingest ------------------------------------------------------------------

// errStopFetch ends a fetch early without failing the ingest.
var errStopFetch = errors.New("stop fetch")

// errNodeUnreachable is a Node parse that never got an answer: the message
// stays unread (the cursor stops before it) and the next check retries it,
// where Node in-process would always have parsed it.
var errNodeUnreachable = errors.New("email: Node parser unreachable")

// ingest is EmailAccountRunner.ingestNew on an open, selected connection.
func (m *Manager) ingest(ctx context.Context, id string, ic *imapConn, uidValidity string) (int, error) {
	acct, err := m.account(ctx, id)
	if err != nil || acct == nil {
		return 0, err
	}
	validity := any(nil)
	if uidValidity != "" {
		validity = uidValidity
	}
	since := acct.LastUID
	if uidValidity != "" && acct.UIDValidity != "" && uidValidity != acct.UIDValidity {
		// The mailbox was rebuilt: UIDs restarted.
		since = 0
	}
	if since == 0 {
		// First sync (or reset): only mail from now on.
		next, err := ic.uidNext()
		if err != nil {
			return 0, err
		}
		last := int64(next) - 1
		if last < 0 {
			last = 0
		}
		return 0, m.updateAccount(ctx, id, [][2]any{{"last_uid", last}, {"uid_validity", validity}, {"last_checked_at", dbrow.Now()}})
	}
	maxSeen := since
	ingested := 0
	var arrived []any
	err = ic.fetchSince(since, func(uid uint32, source []byte) error {
		if uid <= since {
			return nil // some servers echo the anchor
		}
		maxSeen = max(maxSeen, uid)
		if source == nil {
			return nil
		}
		mail, err := m.store(ctx, acct, uid, source, storeOpt{})
		if errors.Is(err, errNodeUnreachable) {
			log.Printf("[email] uid %d for %s: %v; retried on the next check", uid, acct.Name, err)
			maxSeen = uid - 1
			return errStopFetch
		}
		if err != nil {
			log.Printf("[email] Failed to ingest uid %d for %s: %v", uid, acct.Name, err)
			return nil
		}
		if mail != nil {
			arrived = append(arrived, mail)
		}
		ingested++
		return nil
	})
	if err != nil && !errors.Is(err, errStopFetch) {
		return 0, err
	}
	if maxSeen > since || uidValidity != acct.UIDValidity {
		if err := m.updateAccount(ctx, id, [][2]any{{"last_uid", int64(maxSeen)}, {"uid_validity", validity}, {"last_checked_at", dbrow.Now()}}); err != nil {
			return 0, err
		}
	}
	if len(arrived) > 0 && acct.Notify && m.Notify != nil {
		if err := m.Notify(ctx, acct.Name, arrived); err != nil {
			log.Printf("[Email] new-mail notification failed: %v", err)
		}
	}
	if len(arrived) > 0 {
		d := jsonx.NewObject()
		d.Set("accountId", acct.ID)
		d.Set("accountName", acct.Name)
		d.Set("notify", acct.Notify)
		d.Set("mails", arrived)
		m.broadcast(ctx, "inbox_mail_batch", d)
	}
	return ingested, nil
}

// nodeParsed is the answer of Node's parse op.
type nodeParsed struct {
	Error       *string  `json:"error"`
	MessageID   *string  `json:"messageId"`
	Subject     *string  `json:"subject"`
	From        []string `json:"from"`
	To          []string `json:"to"`
	Cc          []string `json:"cc"`
	Date        *string  `json:"date"`
	Text        string   `json:"text"`
	HTML        *string  `json:"html"`
	Attachments []struct {
		Filename    *string  `json:"filename"`
		ContentType *string  `json:"contentType"`
		Size        *float64 `json:"size"`
		Content     string   `json:"content"`
	} `json:"attachments"`
}

// nodeParse hands a message outside parse.go's subset to mailparser.
func (m *Manager) nodeParse(ctx context.Context, raw []byte) (*parsedMail, error) {
	if m.Parse == nil {
		return nil, errNodeUnreachable
	}
	f, err := os.CreateTemp("", "alma-mail-*.eml")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	out, err := m.Parse(ctx, f.Name())
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errNodeUnreachable, err)
	}
	var p nodeParsed
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, fmt.Errorf("%w: %v", errNodeUnreachable, err)
	}
	if p.Error != nil {
		return nil, errors.New(*p.Error)
	}
	pm := &parsedMail{MessageID: p.MessageID, Subject: p.Subject, From: p.From, To: p.To, Cc: p.Cc, Date: p.Date, Text: p.Text, HTML: p.HTML}
	for _, a := range p.Attachments {
		content, err := base64.StdEncoding.DecodeString(a.Content)
		if err != nil {
			return nil, fmt.Errorf("%w: attachment: %v", errNodeUnreachable, err)
		}
		pa := parsedAttachment{Filename: a.Filename, ContentType: a.ContentType, Content: content}
		if a.Size != nil {
			n := int64(*a.Size)
			pa.Size = &n
		}
		pm.Attachments = append(pm.Attachments, pa)
	}
	return pm, nil
}

// inboxItemID is `mail_${Math.random().toString(36).slice(2, 12)}`.
func inboxItemID() string {
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	b := []byte("mail_")
	for range 10 {
		n, _ := rand.Int(rand.Reader, big.NewInt(36))
		b = append(b, digits[n.Int64()])
	}
	return string(b)
}

// jsSlice is String.prototype.slice(0, n) in UTF-16 units; a surrogate
// pair cut in half leaves a lone high surrogate in JS, which SQLite gets
// as U+FFFD.
func jsSlice(s string, n int) string {
	units := 0
	for i, r := range s {
		w := utf16.RuneLen(r)
		if w < 1 {
			w = 1
		}
		if units+w > n {
			if units < n {
				return s[:i] + "�"
			}
			return s[:i]
		}
		units += w
	}
	return s
}

// collapseJSSpace is s.replace(/\s+/g, ' ').
func collapseJSSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	in := false
	for _, r := range s {
		if jsonx.IsJSSpace(r) {
			if !in {
				b.WriteByte(' ')
			}
			in = true
			continue
		}
		in = false
		b.WriteRune(r)
	}
	return b.String()
}

func strList(v []string) []any {
	out := make([]any, 0, len(v))
	for _, s := range v {
		out = append(out, s)
	}
	return out
}

// store is EmailAccountRunner.storeMessage: the new-mail entry of the
// batch ({from, subject}), or nil when the message is already in.
// storeOpt is how a message came in: dir names its attachment folder (the
// UID when empty: INBOX's own mail), backfill marks mail the user asked for
// (`alma mail unread`) rather than mail that just arrived.
type storeOpt struct {
	dir      string
	backfill bool
}

func (m *Manager) store(ctx context.Context, acct *account, uid uint32, raw []byte, opt storeOpt) (*jsonx.Object, error) {
	pm, ok := parseMail(raw)
	if !ok {
		var err error
		if pm, err = m.nodeParse(ctx, raw); err != nil {
			return nil, err
		}
	}
	db, err := m.db()
	if err != nil {
		return nil, err
	}
	messageID := "uid-" + strconv.FormatUint(uint64(uid), 10) + "@" + acct.ImapHost
	if pm.MessageID != nil {
		messageID = *pm.MessageID
	}
	dup := func(q interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}) (bool, error) {
		var one int
		err := q.QueryRowContext(ctx, `SELECT 1 FROM "inbox_items" WHERE "account_id" = ? AND "message_id" = ? LIMIT 1`, acct.ID, messageID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
	if d, err := dup(db); err != nil || d {
		return nil, err
	}

	// Attachments to disk: userData/email-attachments/<account>/<uid>/
	atts := []any{}
	if len(pm.Attachments) > 0 {
		key := opt.dir
		if key == "" {
			key = strconv.FormatUint(uint64(uid), 10)
		}
		dir := filepath.Join(m.DataDir, "email-attachments", acct.ID, key)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		for i, a := range pm.Attachments {
			name := "attachment-" + strconv.Itoa(i+1)
			if a.Filename != nil && *a.Filename != "" {
				name = *a.Filename
			}
			name = strings.NewReplacer("/", "_", `\`, "_").Replace(name)
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, a.Content, 0o644); err != nil {
				return nil, err
			}
			size := int64(len(a.Content))
			if a.Size != nil {
				size = *a.Size
			}
			mime := "application/octet-stream"
			if a.ContentType != nil && *a.ContentType != "" {
				mime = *a.ContentType
			}
			o := jsonx.NewObject()
			o.Set("filename", name)
			o.Set("path", p)
			o.Set("size", size)
			o.Set("mime", mime)
			atts = append(atts, o)
		}
	}

	bodyText := jsSlice(pm.Text, maxBodyChars)
	subject := "(no subject)"
	if pm.Subject != nil {
		subject = *pm.Subject
	}
	var from any
	if len(pm.From) > 0 {
		from = pm.From[0]
	}
	now := dbrow.Now()
	date := now
	if pm.Date != nil {
		date = *pm.Date
	}
	var html any
	if pm.HTML != nil {
		html = jsSlice(*pm.HTML, maxBodyChars)
	}
	id := inboxItemID()
	args := []any{
		id, acct.ID, int64(uid), messageID, subject, from,
		jsonx.MarshalString(strList(pm.To)), jsonx.MarshalString(strList(pm.Cc)), date,
		jsSlice(jsonx.TrimJS(collapseJSSpace(bodyText)), snippetChars), bodyText, html,
		jsonx.MarshalString(atts), "pending", nil, nil, now, now,
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	if d, err := dup(tx); err != nil || d {
		return nil, err
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(args)), ", ")
	if _, err := tx.ExecContext(ctx, `INSERT INTO "inbox_items" (`+inboxTable.Columns()+`) VALUES (`+marks+`)`, args...); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	ev := jsonx.NewObject()
	ev.Set("id", id)
	ev.Set("accountId", acct.ID)
	ev.Set("accountName", acct.Name)
	ev.Set("subject", subject)
	ev.Set("from", from)
	ev.Set("attachmentCount", int64(len(atts)))
	if opt.backfill {
		ev.Set("backfill", true)
	}
	m.broadcast(ctx, "inbox_item_new", ev)
	mail := jsonx.NewObject()
	mail.Set("from", from)
	mail.Set("subject", subject)
	return mail, nil
}

// oneShot is checkNow without a live connection: connect, ingest, log out.
func (m *Manager) oneShot(ctx context.Context, id string) (int, error) {
	acct, err := m.account(ctx, id)
	if err != nil || acct == nil {
		return 0, err
	}
	ic, merr := imapOpen(ctx, acct.imap())
	if merr != nil {
		return 0, merr
	}
	defer ic.close()
	validity, merr := ic.selectInbox()
	if merr != nil {
		return 0, merr
	}
	n, err := m.ingest(ctx, id, ic, validity)
	if err != nil {
		return 0, err
	}
	m.setStatus(ctx, id, "connected", nil)
	return n, nil
}

// ---- runners -------------------------------------------------------------------

type checkResult struct {
	n   int
	err error
}

// liveConn is a runner's connection while it serves: checks are handed to
// its loop, which owns the client.
type liveConn struct {
	reqs chan chan checkResult
	dead chan struct{}
}

type runner struct {
	m        *Manager
	id       string
	ctx      context.Context
	cancel   context.CancelFunc
	checking atomic.Bool

	mu   sync.Mutex
	live *liveConn
}

func (r *runner) stopped() bool { return r.ctx.Err() != nil }

func (r *runner) start() {
	r.m.wg.Add(2)
	go func() {
		defer r.m.wg.Done()
		r.connectLoop()
	}()
	go func() {
		defer r.m.wg.Done()
		t := time.NewTicker(safetyPoll)
		defer t.Stop()
		for {
			select {
			case <-r.ctx.Done():
				return
			case <-t.C:
				if _, err := r.checkNow(r.ctx); err != nil {
					log.Printf("[email] poll %s: %v", r.id, err)
				}
			}
		}
	}()
}

func (r *runner) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-r.ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// connectLoop is EmailAccountRunner.connectLoop.
func (r *runner) connectLoop() {
	delay := reconnectBase
	for !r.stopped() {
		acct, err := r.m.account(r.ctx, r.id)
		if err != nil {
			log.Printf("[email] runner %s: %v", r.id, err)
		}
		if acct == nil || !acct.Enabled {
			return
		}
		connected, err := r.session(acct)
		if connected {
			delay = reconnectBase
		}
		if r.stopped() {
			return
		}
		if err != nil {
			msg := err.Error()
			r.m.setStatus(r.ctx, r.id, "error", &msg)
		}
		if !r.sleep(delay) {
			return
		}
		delay = min(delay*2, reconnectMax)
	}
}

// errDropped is the end of a served connection; Node sets no status then.
var errDropped = errors.New("connection closed")

// session connects, ingests what is new and serves the connection until it
// drops (nil error) or fails before serving (the error for the status).
func (r *runner) session(acct *account) (connected bool, err error) {
	ic, merr := imapOpen(r.ctx, acct.imap())
	if merr != nil {
		return false, merr
	}
	defer ic.close()
	unwatch := context.AfterFunc(r.ctx, func() { ic.c.Close() })
	defer unwatch()
	validity, merr := ic.selectInbox()
	if merr != nil {
		return false, merr
	}
	r.m.setStatus(r.ctx, r.id, "connected", nil)
	lc := &liveConn{reqs: make(chan chan checkResult), dead: make(chan struct{})}
	r.mu.Lock()
	r.live = lc
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.live = nil
		r.mu.Unlock()
		close(lc.dead)
	}()
	if _, err := r.m.ingest(r.ctx, r.id, ic, validity); err != nil {
		return true, err
	}
	// Node listens for EXISTS only from here on.
	select {
	case <-ic.exists:
	default:
	}
	r.serve(ic, lc, validity)
	return true, nil
}

// serve is the IDLE wait: new mail and checks run an ingest between IDLEs.
func (r *runner) serve(ic *imapConn, lc *liveConn, validity string) {
	idleOK := ic.caps.Has(imap.CapIdle)
	for {
		var idle *imapclient.IdleCommand
		var noop <-chan time.Time
		var timer *time.Timer
		if idleOK {
			var err error
			if idle, err = ic.c.Idle(); err != nil {
				return
			}
		} else {
			timer = time.NewTimer(imapNoopInterval)
			noop = timer.C
		}
		ok := r.serveOnce(ic, lc, validity, idle, noop)
		if timer != nil {
			timer.Stop()
		}
		if !ok {
			return
		}
	}
}

// serveOnce waits out one IDLE (or NOOP interval); false ends the session.
func (r *runner) serveOnce(ic *imapConn, lc *liveConn, validity string, idle *imapclient.IdleCommand, noop <-chan time.Time) bool {
	endIdle := func() bool {
		if idle == nil {
			return true
		}
		return idle.Close() == nil && idle.Wait() == nil
	}
	select {
	case <-r.ctx.Done():
		endIdle()
		return false
	case <-ic.c.Closed():
		return false
	case <-noop:
		return ic.c.Noop().Wait() == nil
	case <-ic.exists:
		if !endIdle() {
			return false
		}
		if _, err := r.m.ingest(r.ctx, r.id, ic, validity); err != nil {
			log.Printf("[email] ingest %s: %v", r.id, err)
		}
		return true
	case reply := <-lc.reqs:
		if !endIdle() {
			reply <- checkResult{err: errDropped}
			return false
		}
		n, err := r.m.ingest(r.ctx, r.id, ic, validity)
		reply <- checkResult{n, err}
		return true
	}
}

// checkNow is EmailAccountRunner.checkNow.
func (r *runner) checkNow(ctx context.Context) (int, error) {
	if !r.checking.CompareAndSwap(false, true) {
		return 0, nil
	}
	defer r.checking.Store(false)
	r.mu.Lock()
	lc := r.live
	r.mu.Unlock()
	if lc != nil {
		reply := make(chan checkResult, 1)
		select {
		case lc.reqs <- reply:
			res := <-reply
			if !errors.Is(res.err, errDropped) {
				return res.n, res.err
			}
		case <-lc.dead:
		}
	}
	return r.m.oneShot(ctx, r.id)
}

// Sync is syncRunners(): one runner per enabled account.
func (m *Manager) Sync(ctx context.Context) error {
	db, err := m.db()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT "id", "enabled" FROM "email_accounts"`)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	var order []string
	for rows.Next() {
		var id string
		var enabled int64
		if err := rows.Scan(&id, &enabled); err != nil {
			rows.Close()
			return err
		}
		if enabled != 0 {
			want[id] = true
			order = append(order, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	if m.runners == nil {
		m.runners = map[string]*runner{}
	}
	for id, r := range m.runners {
		if !want[id] {
			r.cancel()
			delete(m.runners, id)
		}
	}
	for _, id := range order {
		if _, ok := m.runners[id]; !ok {
			ctx, cancel := context.WithCancel(context.Background())
			r := &runner{m: m, id: id, ctx: ctx, cancel: cancel}
			m.runners[id] = r
			r.start()
		}
	}
	return nil
}

// CheckNow is checkNow(accountId): through the account's runner, or a
// one-off connection for a disabled account.
func (m *Manager) CheckNow(ctx context.Context, id string) (int, error) {
	m.mu.Lock()
	r := m.runners[id]
	m.mu.Unlock()
	if r != nil {
		return r.checkNow(ctx)
	}
	return m.oneShot(ctx, id)
}

// StopAll is stopAll(), at shutdown: the runners log out, and no new one
// starts. It waits up to five seconds for them.
func (m *Manager) StopAll() {
	m.mu.Lock()
	m.closed = true
	for id, r := range m.runners {
		r.cancel()
		delete(m.runners, id)
	}
	m.mu.Unlock()
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// ServeNode answers Node's emailChannelManager (NodeBridgePath): {op:
// 'sync'} reconciles the runners, {op: 'check', accountId} is checkNow and
// answers {ingested} or {error}; {op: 'unread', accountId, folder, limit} and
// {op: 'folders', accountId} are Unread and Folders.
func (m *Manager) ServeNode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Op        string `json:"op"`
		AccountID string `json:"accountId"`
		Folder    string `json:"folder"`
		Limit     int    `json:"limit"`
	}
	out := jsonx.NewObject()
	status := http.StatusOK
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		status = http.StatusBadRequest
		out.Set("error", err.Error())
	} else {
		ctx := context.WithoutCancel(r.Context())
		switch in.Op {
		case "sync":
			if err := m.Sync(ctx); err != nil {
				status = http.StatusInternalServerError
				out.Set("error", err.Error())
			}
		case "check":
			n, err := m.CheckNow(ctx, in.AccountID)
			if err != nil {
				out.Set("error", err.Error())
			} else {
				out.Set("ingested", int64(n))
			}
		case "unread":
			res, err := m.Unread(ctx, in.AccountID, in.Folder, in.Limit)
			if err != nil {
				out.Set("error", err.Error())
			} else {
				out.Set("folder", res.Folder)
				out.Set("unread", int64(res.Unread))
				out.Set("ingested", int64(res.Ingested))
			}
		case "folders":
			fs, err := m.Folders(ctx, in.AccountID)
			if err != nil {
				out.Set("error", err.Error())
			} else {
				list := make([]any, 0, len(fs))
				for _, f := range fs {
					list = append(list, f.json())
				}
				out.Set("folders", list)
			}
		default:
			status = http.StatusBadRequest
			out.Set("error", "unknown op")
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(jsonx.Marshal(out))
}
