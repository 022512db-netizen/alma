package email

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/emersion/go-imap/v2"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The runners only follow INBOX, and only mail that arrives after the account
// is connected. Mail already sitting unread in INBOX or in another folder is
// pulled on request (`alma mail unread`, Discord: tangcuyu): read-only, never
// marking anything seen, newest first, at most maxUnread a call. Backfilled
// items are not routed to the main conversation as new mail.

const (
	defaultUnread = 50
	maxUnread     = 500
)

// UnreadResult is one `alma mail unread` pass.
type UnreadResult struct {
	Folder   string
	Unread   int // unread messages in the folder
	Ingested int // new inbox items from them
}

// Folder is one selectable mailbox and its counts.
type Folder struct {
	Path     string
	Messages *uint32
	Unseen   *uint32
}

func (f Folder) json() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("path", f.Path)
	if f.Messages != nil {
		o.Set("messages", int64(*f.Messages))
	}
	if f.Unseen != nil {
		o.Set("unseen", int64(*f.Unseen))
	}
	return o
}

// unreadDir is where a backfilled message's attachments go: a folder's UIDs
// are its own, so another folder's mail never lands on INBOX's.
func unreadDir(folder string, uid imap.UID) string {
	if strings.EqualFold(folder, "INBOX") {
		return ""
	}
	safe := strings.NewReplacer("/", "_", `\`, "_", ".", "_", ":", "_").Replace(folder)
	return safe + "-" + uidString(uid)
}

func uidString(u imap.UID) string { return strconv.FormatUint(uint64(u), 10) }

// Unread pulls a folder's unread mail into the inbox.
func (m *Manager) Unread(ctx context.Context, id, folder string, limit int) (UnreadResult, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if limit <= 0 {
		limit = defaultUnread
	}
	limit = min(limit, maxUnread)
	res := UnreadResult{Folder: folder}
	acct, err := m.account(ctx, id)
	if err != nil || acct == nil {
		return res, err
	}
	ic, merr := imapOpen(ctx, acct.imap())
	if merr != nil {
		return res, merr
	}
	defer ic.close()
	if _, err := ic.c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return res, fmt.Errorf("open folder %q: %w (alma mail folders lists them)", folder, err)
	}
	found, err := ic.c.UIDSearch(&imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagSeen}}, nil).Wait()
	if err != nil {
		return res, fmt.Errorf("search unread in %q: %w", folder, err)
	}
	uids := found.AllUIDs()
	res.Unread = len(uids)
	slices.Sort(uids)
	if len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	if len(uids) == 0 {
		return res, nil
	}
	section := &imap.FetchItemBodySection{Peek: true}
	cmd := ic.c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}})
	var ferr error
	for {
		msg := cmd.Next()
		if msg == nil {
			break
		}
		buf, err := msg.Collect()
		if err != nil {
			ferr = err
			break
		}
		src := buf.FindBodySection(section)
		if src == nil {
			continue
		}
		mail, err := m.store(ctx, acct, uint32(buf.UID), src, storeOpt{dir: unreadDir(folder, buf.UID), backfill: true})
		if err != nil {
			ferr = err
			break
		}
		if mail != nil {
			res.Ingested++
		}
	}
	if err := cmd.Close(); err != nil && ferr == nil {
		ferr = err
	}
	return res, ferr
}

// Folders lists the account's selectable mailboxes with their counts.
func (m *Manager) Folders(ctx context.Context, id string) ([]Folder, error) {
	acct, err := m.account(ctx, id)
	if err != nil || acct == nil {
		return nil, err
	}
	ic, merr := imapOpen(ctx, acct.imap())
	if merr != nil {
		return nil, merr
	}
	defer ic.close()
	list, err := ic.c.List("", "*", nil).Collect()
	if err != nil {
		return nil, commandFailed(err)
	}
	out := make([]Folder, 0, len(list))
	for _, l := range list {
		if slices.Contains(l.Attrs, imap.MailboxAttrNoSelect) || slices.Contains(l.Attrs, imap.MailboxAttrNonExistent) {
			continue
		}
		f := Folder{Path: l.Mailbox}
		if st, err := ic.c.Status(l.Mailbox, &imap.StatusOptions{NumMessages: true, NumUnseen: true}).Wait(); err == nil {
			f.Messages, f.Unseen = st.NumMessages, st.NumUnseen
		}
		out = append(out, f)
	}
	return out, nil
}
