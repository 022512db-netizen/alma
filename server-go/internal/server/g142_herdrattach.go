package server

// G142: a herdr task started from a conversation carries the paths of the
// files the user sent in that turn (options.turnAttachments, server.ts
// recordTurnAttachments). Every turn records them in its messages' metadata
// before it generates, so Go answers from there; a file not yet saved (or a
// message Go does not read as Node would) is saved by Node.

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// herdrAttachTimeout bounds one turnAttachments call (Node may fetch a URL).
const herdrAttachTimeout = 2 * time.Minute

// herdrTurnAttachments is options.turnAttachments: recordTurnAttachments
// (electron/services/turnAttachments.ts) for thread and message.
func (s *Server) herdrTurnAttachments(thread string, message *string) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), herdrAttachTimeout)
	defer cancel()
	if got, ok := s.herdrTurnAttachmentsGo(ctx, thread, message); ok {
		return got, nil
	}
	if s.Bridge == nil {
		return nil, errors.New("node server is not available")
	}
	return s.Bridge.TurnAttachments(ctx, thread, message)
}

// herdrTurnAttachmentsGo answers when every file of the turn is already
// saved (stored paths that all exist); ok is false for Node's.
func (s *Server) herdrTurnAttachmentsGo(ctx context.Context, thread string, message *string) ([]any, bool) {
	db := s.DB()
	if db == nil {
		return nil, false
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, false
	}
	th, err := threadshttp.ReadThreadLive(tx, thread)
	tx.Rollback()
	if err != nil {
		return nil, false
	}
	all := []any{}
	if th == nil {
		return all, true // getActivePathMessages: []
	}
	rows, ok := th.Val("messages").([]any)
	if !ok {
		return nil, false
	}
	id := ""
	if message != nil {
		id = *message
	}
	turn, ok := turnUserRows(rows, id)
	if !ok {
		return nil, false
	}
	for _, row := range turn {
		parts, ok := turnFileParts(row.Val("message"))
		if !ok {
			return nil, false
		}
		if parts == 0 {
			continue
		}
		var stored []any
		if meta, isObj := jsonx.AsObject(row.Val("metadata")); isObj {
			stored = storedTurnAttachments(meta.Val("attachments"))
		}
		if len(stored) < parts {
			return nil, false // to be saved
		}
		for _, a := range stored {
			p := a.(*jsonx.Object).Val("path").(string)
			if !filepath.IsAbs(p) {
				return nil, false // existsSync reads it from Node's cwd
			}
			if _, err := os.Stat(p); err != nil {
				return nil, false
			}
		}
		all = append(all, stored...)
	}
	return all, true
}

// turnUserRows is turnUserMessages(rows, messageId): the user messages after
// the last assistant reply before messageId ("" none). ok is false for a row
// Go does not read as Node would.
func turnUserRows(rows []any, messageID string) ([]*jsonx.Object, bool) {
	objs := make([]*jsonx.Object, len(rows))
	at := -1
	for i, r := range rows {
		o, ok := jsonx.AsObject(r)
		if !ok {
			return nil, false
		}
		id, ok := o.Val("id").(string)
		if !ok {
			return nil, false
		}
		objs[i] = o
		if at < 0 && messageID != "" && (id == messageID || strings.HasSuffix(id, "--"+messageID)) {
			at = i
		}
	}
	end := len(objs)
	if at >= 0 {
		end = at
	}
	start := 0
	for i := end - 1; i >= 0; i-- {
		if turnRole(objs[i]) == "assistant" {
			start = i + 1
			break
		}
	}
	var out []*jsonx.Object
	for _, o := range objs[start:] {
		if turnRole(o) == "user" {
			out = append(out, o)
		}
	}
	return out, true
}

// turnRole is m.message?.role ("" for none).
func turnRole(m *jsonx.Object) string {
	if msg, ok := jsonx.AsObject(m.Val("message")); ok {
		r, _ := msg.Val("role").(string)
		return r
	}
	return ""
}

// turnFileParts counts filePartsOf(message): parts of type "file" with a
// non-empty string url. ok is false for parts Node iterates its own way
// (a string) or throws on.
func turnFileParts(message any) (int, bool) {
	msg, ok := jsonx.AsObject(message)
	if !ok {
		return 0, message == nil // message?.parts: a null message has none
	}
	parts := msg.Val("parts")
	if parts == nil {
		return 0, true
	}
	list, ok := parts.([]any)
	if !ok {
		return 0, false
	}
	n := 0
	for _, p := range list {
		po, ok := jsonx.AsObject(p)
		if !ok {
			continue
		}
		if po.Val("type") != "file" {
			continue
		}
		if u, ok := po.Val("url").(string); ok && u != "" {
			n++
		}
	}
	return n, true
}

// storedTurnAttachments is storedAttachments(value): the entries with a
// string path and mediaType, as stored.
func storedTurnAttachments(v any) []any {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []any
	for _, e := range list {
		o, ok := jsonx.AsObject(e)
		if !ok {
			continue
		}
		_, okP := o.Val("path").(string)
		_, okM := o.Val("mediaType").(string)
		if okP && okM {
			out = append(out, o)
		}
	}
	return out
}
