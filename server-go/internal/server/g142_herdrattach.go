package server

// G142: a herdr task started from a conversation carries the paths of the
// files the user sent in that turn (options.turnAttachments, server.ts
// recordTurnAttachments). Every turn records them in its messages' metadata
// before it generates, so Go answers from there. A file not yet saved is
// saved here (G146) when Go reads it as Node would, else by Node.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/attachments"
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

// herdrTurnAttachmentsGo is recordTurnAttachments where Go reads every
// message and file of the turn as Node would; ok is false for Node's.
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
	type toSave struct {
		id    string
		files []*attachments.TurnFile
	}
	var plan []toSave
	var order []any // a stored list, or a plan's index (int)
	for _, row := range turn {
		parts, ok := turnFileParts(row.Val("message"))
		if !ok {
			return nil, false
		}
		if len(parts) == 0 {
			continue
		}
		var stored []any
		if meta, isObj := jsonx.AsObject(row.Val("metadata")); isObj {
			stored = storedTurnAttachments(meta.Val("attachments"))
		}
		saved := len(stored) >= len(parts)
		for _, a := range stored {
			if !saved {
				break
			}
			p := a.(*jsonx.Object).Val("path").(string)
			if !filepath.IsAbs(p) {
				return nil, false // existsSync reads it from Node's cwd
			}
			if _, err := os.Stat(p); err != nil {
				saved = false
			}
		}
		if saved {
			order = append(order, stored)
			continue
		}
		// G146: to be saved, here when Go reads every part as Node would.
		id, _ := row.Val("id").(string)
		files, ok := s.turnFilesToSave(id, parts)
		if !ok {
			return nil, false
		}
		order = append(order, len(plan))
		plan = append(plan, toSave{id, files})
	}
	for _, o := range order {
		stored, isStored := o.([]any)
		if isStored {
			all = append(all, stored...)
			continue
		}
		p := plan[o.(int)]
		saved := []any{}
		for _, f := range p.files {
			if err := f.Write(); err != nil {
				log.Printf("[attachments] failed to save %s: %v", f.Path, err)
				continue
			}
			saved = append(saved, f.Desc)
		}
		if len(saved) > 0 {
			patch := jsonx.NewObject()
			patch.Set("attachments", saved)
			if _, err := s.trash.UpdateMessageMetadataQuiet(ctx, p.id, patch); err != nil {
				return nil, false // Node writes it (and finds the files saved)
			}
		}
		all = append(all, saved...)
	}
	return all, true
}

// turnFilesToSave is recordTurnAttachments' saving of a message's parts
// (bytesOf, then saveAttachment) up to the writes; ok is false for Node's.
func (s *Server) turnFilesToSave(id string, parts []turnPart) ([]*attachments.TurnFile, bool) {
	if s.trash == nil || s.cfg.DataDir == "" {
		return nil, false
	}
	root := filepath.Join(s.cfg.DataDir, "attachments")
	var out []*attachments.TurnFile
	for _, p := range parts {
		b, ok := attachments.TurnFileBytes(s.cfg.DataDir, p.url)
		if !ok {
			return nil, false
		}
		if len(b) == 0 {
			name := p.filename
			if name == "" {
				name = p.url
			}
			log.Printf("[attachments] no bytes for %.200s in %s", name, id)
			continue
		}
		f, ok := attachments.PrepareTurnFile(root, b, p.filename, p.mediaType)
		if !ok {
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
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

// turnPart is a FilePartRef ("" for a mediaType or filename that is not
// a string; every use reads the empty string as none).
type turnPart struct{ url, mediaType, filename string }

// turnFileParts is filePartsOf(message): parts of type "file" with a
// non-empty string url. ok is false for parts Node iterates its own way
// (a string) or throws on.
func turnFileParts(message any) ([]turnPart, bool) {
	msg, ok := jsonx.AsObject(message)
	if !ok {
		return nil, message == nil // message?.parts: a null message has none
	}
	parts := msg.Val("parts")
	if parts == nil {
		return nil, true
	}
	list, ok := parts.([]any)
	if !ok {
		return nil, false
	}
	var out []turnPart
	for _, p := range list {
		po, ok := jsonx.AsObject(p)
		if !ok {
			continue
		}
		if po.Val("type") != "file" {
			continue
		}
		if u, ok := po.Val("url").(string); ok && u != "" {
			mt, _ := po.Val("mediaType").(string)
			fn, _ := po.Val("filename").(string)
			out = append(out, turnPart{u, mt, fn})
		}
	}
	return out, true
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
