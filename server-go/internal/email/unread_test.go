package email

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
)

func (m *mockMail) deliverTo(folder, raw string, flags ...imap.Flag) {
	m.t.Helper()
	b := []byte(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n"))
	if _, err := m.user.Append(folder, literal{bytes.NewReader(b), int64(len(b))}, &imap.AppendOptions{Flags: flags}); err != nil {
		m.t.Fatal(err)
	}
}

// Mail already waiting unread, in INBOX or another folder, comes in on
// request; read mail stays out, nothing is marked seen (Discord: tangcuyu).
func TestUnreadBackfill(t *testing.T) {
	h := newMailHarness(t, true)
	h.addAccount(t, "em_a", false, mockPass)
	if err := h.mock.user.Create("Work", nil); err != nil {
		t.Fatal(err)
	}
	h.mock.deliverTo("INBOX", "From: a@x\nSubject: read one\nMessage-ID: <r1@x>\n\nseen\n", imap.FlagSeen)
	h.mock.deliverTo("INBOX", "From: a@x\nSubject: old unread\nMessage-ID: <u1@x>\n\nwaiting\n")
	h.mock.deliverTo("Work", "From: b@x\nSubject: w1\nMessage-ID: <w1@x>\n\none\n")
	h.mock.deliverTo("Work", "From: b@x\nSubject: w2\nMessage-ID: <w2@x>\n\ntwo\n")
	h.mock.deliverTo("Work", "From: b@x\nSubject: w3\nMessage-ID: <w3@x>\n\nthree\n")
	ctx := context.Background()

	res, err := h.mgr.Unread(ctx, "em_a", "", 0)
	if err != nil || res.Folder != "INBOX" || res.Unread != 1 || res.Ingested != 1 {
		t.Fatalf("inbox: %+v %v", res, err)
	}
	if got := h.count(t, `SELECT COUNT(*) FROM inbox_items WHERE message_id = '<r1@x>'`); got != 0 {
		t.Fatal("read mail was pulled in")
	}
	h.mu.Lock()
	evs := fmt.Sprint(h.events)
	h.mu.Unlock()
	if !strings.Contains(evs, `"backfill":true`) {
		t.Fatalf("backfill not marked: %s", evs)
	}
	if ev := h.takeEvents(); fmt.Sprint(ev) != "[inbox_item_new]" {
		t.Fatalf("events %v", ev) // no new-mail notification, no batch
	}

	// The newest two of Work's three.
	res, err = h.mgr.Unread(ctx, "em_a", "Work", 2)
	if err != nil || res.Unread != 3 || res.Ingested != 2 {
		t.Fatalf("work: %+v %v", res, err)
	}
	if got := h.count(t, `SELECT COUNT(*) FROM inbox_items WHERE message_id IN ('<w2@x>', '<w3@x>')`); got != 2 {
		t.Fatalf("newest not taken: %d", got)
	}
	// Again: already in, nothing new.
	if res, err = h.mgr.Unread(ctx, "em_a", "Work", 0); err != nil || res.Ingested != 1 {
		t.Fatalf("again: %+v %v", res, err)
	}

	fs, err := h.mgr.Folders(ctx, "em_a")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]uint32{}
	for _, f := range fs {
		if f.Unseen != nil {
			got[f.Path] = *f.Unseen
		}
	}
	if got["INBOX"] != 1 || got["Work"] != 3 {
		t.Fatalf("folders (still unseen after the pulls) %v", got)
	}
	if _, err := h.mgr.Unread(ctx, "em_a", "Nope", 0); err == nil || !strings.Contains(err.Error(), `"Nope"`) {
		t.Fatalf("missing folder: %v", err)
	}
	// The runner's cursor is untouched.
	if got := h.count(t, `SELECT last_uid FROM email_accounts WHERE id = 'em_a'`); got != 0 {
		t.Fatalf("last_uid %d", got)
	}
}
