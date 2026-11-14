package email

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// ---- connectivity test, manual check, send -------------------------------------

// primitive is String(b[key] || ""); ok is false for an object or array
// (String() would run its toString) or a number this port does not format.
func primitive(b *jsonx.Object, key string) (string, bool) {
	v := b.Val(key)
	if !jsonx.Truthy(v) {
		return "", true
	}
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return "true", true
	case float64:
		return jsonx.FormatNumber(x), true
	}
	return "", false
}

// mailPort is Number(b[key]) || def, where the port is one a socket takes.
func mailPort(b *jsonx.Object, key string, def int64) (int, bool) {
	n, err := port(b, key, def)
	if err != nil || n < 1 || n > 65535 {
		return 0, false
	}
	return int(n), true
}

// testAccount is POST /api/email/accounts/test: imapflow's connect and
// nodemailer's verify with the given settings. Where either fails in a way
// this port does not word as Node does, the request goes to Node (the test
// writes nothing).
func (s *Service) testAccount(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	b, ok := jsonBody(r, body, over)
	if !ok {
		return errDefer
	}
	b = b.Clone()
	if id := b.Val("accountId"); jsonx.Truthy(id) && !jsonx.Truthy(b.Val("password")) {
		sid, ok := id.(string)
		if !ok {
			return errDefer
		}
		var existing *jsonx.Object
		if err := readTx(r.Context(), db, func(tx *sql.Tx) error {
			existing, err = accountsTable.One(tx, `WHERE "id" = ?`, sid)
			return err
		}); err != nil {
			return err
		}
		if existing != nil {
			b.Set("password", existing.Val("password"))
			if !jsonx.Truthy(b.Val("username")) {
				b.Set("username", existing.Val("username"))
			}
		}
	}
	vals := map[string]string{}
	for _, k := range []string{"imapHost", "smtpHost", "username", "password"} {
		v, ok := primitive(b, k)
		if !ok {
			return errDefer
		}
		vals[k] = v
	}
	imapPort, ok1 := mailPort(b, "imapPort", 993)
	smtpPort, ok2 := mailPort(b, "smtpPort", 465)
	if !ok1 || !ok2 {
		return errDefer
	}
	secure := func(k string) bool { v, ok := b.Get(k); return !ok || v != false }
	ctx := context.WithoutCancel(r.Context())

	res := jsonx.NewObject()
	var msgs []string
	ic, merr := imapOpen(ctx, imapConfig{Host: vals["imapHost"], Port: imapPort, Secure: secure("imapSecure"), User: vals["username"], Pass: vals["password"]})
	if merr != nil {
		if !merr.Mapped {
			return errDefer
		}
		res.Set("imap", false)
		msgs = append(msgs, "IMAP: "+merr.Msg)
	} else {
		res.Set("imap", true)
		go ic.close()
	}
	merr = smtpVerify(ctx, smtpConfig{Host: vals["smtpHost"], Port: smtpPort, Secure: secure("smtpSecure"), User: vals["username"], Pass: vals["password"]})
	if merr != nil {
		if !merr.Mapped {
			return errDefer
		}
		res.Set("smtp", false)
		msgs = append(msgs, "SMTP: "+merr.Msg)
	} else {
		res.Set("smtp", true)
	}
	if len(msgs) > 0 {
		res.Set("error", strings.Join(msgs, "; "))
	}
	httpx.JSON(w, r, http.StatusOK, res)
	return nil
}

// check is POST /api/email/accounts/:id/check: checkNow through the
// account's runner, or a one-off connection.
func (s *Service) check(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	if s.Mail == nil {
		return errDefer
	}
	if _, err := s.db(); err != nil {
		return err
	}
	n, err := s.Mail.CheckNow(context.WithoutCancel(r.Context()), router.Param(r, "id"))
	if err != nil {
		httpx.Error(w, r, http.StatusInternalServerError, err.Error())
		return nil
	}
	o := jsonx.NewObject()
	o.Set("ingested", int64(n))
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// stringList is a draft's address array when every entry is a string.
func stringList(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// send is POST /api/email/inbox/:id/send: the stored draft over the
// account's SMTP, then the item marked done. A draft compose does not
// cover, or a failure before the message went out that this port does not
// word as nodemailer does, leaves the request to Node.
func (s *Service) send(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	id := router.Param(r, "id")
	var item, acct *jsonx.Object
	err = readTx(r.Context(), db, func(tx *sql.Tx) error {
		if item, err = inboxTable.One(tx, `WHERE "id" = ?`, id); err != nil || item == nil {
			return err
		}
		accountID, _ := item.Val("accountId").(string)
		acct, err = accountsTable.One(tx, `WHERE "id" = ?`, accountID)
		return err
	})
	if err != nil {
		return err
	}
	if item == nil {
		return notFound(w, r)
	}
	// parseInboxDraft
	var draft *jsonx.Object
	if raw, ok := item.Val("draft").(string); ok && raw != "" {
		v, ok, err := parse(raw)
		if err != nil {
			return err
		}
		if ok {
			if o, isObj := jsonx.AsObject(v); isObj {
				_, isArr := o.Val("to").([]any)
				_, subj := o.Val("subject").(string)
				_, body := o.Val("body").(string)
				if isArr && subj && body {
					draft = o
				}
			}
		}
	}
	if draft == nil {
		httpx.Error(w, r, http.StatusBadRequest, "No draft on this item — create one first")
		return nil
	}
	if acct == nil {
		httpx.Error(w, r, http.StatusInternalServerError, "Email account not found")
		return nil
	}
	to, ok := stringList(draft.Val("to"))
	if !ok || len(to) == 0 {
		return errDefer
	}
	var cc []string
	switch c := draft.Val("cc").(type) {
	case nil:
	case []any:
		if cc, ok = stringList(c); !ok {
			return errDefer
		}
	default:
		return errDefer
	}
	// inReplyTo: draft.inReplyTo ?? item.messageId, then `|| undefined`.
	irt := draft.Val("inReplyTo")
	if irt == nil {
		irt = item.Val("messageId")
	}
	var inReplyTo string
	switch x := irt.(type) {
	case nil:
	case string:
		inReplyTo = x
	default:
		return errDefer
	}
	from, _ := acct.Val("email").(string)
	m, ok := compose(outMail{From: from, To: to, Cc: cc, Subject: draft.Val("subject").(string), Text: draft.Val("body").(string), InReplyTo: inReplyTo}, time.Now())
	if !ok {
		return errDefer
	}
	str := func(k string) string { v, _ := acct.Val(k).(string); return v }
	num, _ := acct.Val("smtpPort").(float64)
	secure, _ := acct.Val("smtpSecure").(bool)
	cfg := smtpConfig{Host: str("smtpHost"), Port: int(num), Secure: secure, User: str("username"), Pass: str("password")}
	if merr := smtpSend(context.WithoutCancel(r.Context()), cfg, m); merr != nil {
		if !merr.Mapped && !merr.Sent {
			return errDefer
		}
		httpx.Error(w, r, http.StatusInternalServerError, merr.Msg)
		return nil
	}
	now := dbrow.Now()
	if _, err := db.ExecContext(context.WithoutCancel(r.Context()), `UPDATE "inbox_items" SET "status" = ?, "sent_at" = ?, "updated_at" = ? WHERE "id" = ?`, "done", now, now, id); err != nil {
		// The mail is out: answer as Node does when its update throws.
		httpx.Error(w, r, http.StatusInternalServerError, err.Error())
		return nil
	}
	ev := jsonx.NewObject()
	ev.Set("id", id)
	ev.Set("status", "done")
	ev.Set("sentAt", now)
	s.broadcast(r.Context(), "inbox_item_updated", ev)
	o := jsonx.NewObject()
	o.Set("id", id)
	o.Set("sent", true)
	o.Set("messageId", m.MessageID)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}
