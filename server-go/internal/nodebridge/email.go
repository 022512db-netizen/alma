package nodebridge

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// EmailSyncRunners runs emailChannelManager.syncRunners() in Node after the
// Go server wrote an email account row: Node starts the IMAP runner of a
// newly enabled account and stops the runner of a disabled or deleted one.
// Only used while Node owns the runners (the email group off in Go).
func (c *Client) EmailSyncRunners(ctx context.Context) error {
	return c.post(ctx, "/__alma_go/email-sync", jsonx.NewObject())
}

// EmailParse runs mailparser's simpleParser on the raw message at path and
// returns Node's answer: the fields EmailAccountRunner.storeMessage reads
// ({messageId, subject, from, to, cc, date, text, html, attachments}), or
// {error} when simpleParser (or toISOString on its date) throws.
func (c *Client) EmailParse(ctx context.Context, path string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var out json.RawMessage
	err := c.callJSON(ctx, "/__alma_go/email", map[string]any{"op": "parse", "path": path}, &out)
	return out, err
}

// EmailNotify is notifyNewMail(account, mails) in Node: the desktop
// notification for one ingest batch, whose click opens Settings → Channels
// → Email.
func (c *Client) EmailNotify(ctx context.Context, accountName string, mails any) error {
	b := jsonx.NewObject()
	b.Set("op", "notify")
	b.Set("accountName", accountName)
	b.Set("mails", mails)
	return c.post(ctx, "/__alma_go/email", b)
}
