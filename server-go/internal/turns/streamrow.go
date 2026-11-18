// go-bridge(turn-row): the streaming row write of a Go turn in Go.
//
// /turn/row's `stream` op is the hot one: about once a second for the whole
// turn Node re-stringified the snapshot Go had just sent it and ran
// addMessage's update path on it. That path is, for an existing row whose
// snapshot needs none of Node's storage transforms:
//
//	UPDATE chat_messages SET message = JSON.stringify(msg) WHERE id = ?
//	syncGalleryImagesForMessage → DELETE FROM gallery_images WHERE message_id = ?
//
// (no FTS: skipFtsIndex; no broadcast; no metadata). Go now writes exactly
// that itself, in one transaction, after a `touch` op tells it the turn is
// still live (the same abort gate and injected parts the stream op answers).
//
// Everything else stays Node's `stream` op, unchanged:
//   - reasoningEnded (the reasoningDuration metadata write);
//   - a file part (persistUIMessageImages may move a data: URL to the
//     gallery cache, and an image file part is a gallery row);
//   - a tool part whose output holds image_base64 / image_cache_file
//     (externalizeToolImages, gallery rows);
//   - a tool-* output (computer-use excepted) whose JSON is over 50,000
//     bytes: truncateFieldForStorage may cut it. UTF-8 bytes are never fewer
//     than UTF-16 units, so under that bound none of its cuts can apply;
//   - a -0 anywhere (JSON.stringify writes 0, Go -0);
//   - no row yet, or a row a stop already settled (metadata.stopped): the
//     UPDATE matches nothing and Node's op decides, as before;
//   - Node not knowing `touch` (an older child), and ALMA_NODE_TURN_ROW=1.
package turns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/ai/jsjson"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// RowTouch is the /turn/row op that only checks the turn: {aborted,
// injectedParts}, with no write.
const RowTouch = "touch"

// storedToolOutputMax is server.ts MAX_STORED_TOOL_OUTPUT_SIZE.
const storedToolOutputMax = 50_000

// streamRowInGo reports whether Go writes the streaming row (kill switch
// ALMA_NODE_TURN_ROW=1).
func streamRowInGo() bool { return os.Getenv("ALMA_NODE_TURN_ROW") != "1" }

var negZero = regexp.MustCompile(`[:,\[]-0(?:\.0*)?(?:[eE][+-]?\d+)?[,\]}]`)

// streamRowBytes is the text Node's stream op would store for body, or nil
// when the snapshot needs one of Node's transforms (see the file comment).
func streamRowBytes(body []byte) []byte {
	var msg struct {
		Parts []json.RawMessage `json:"parts"`
	}
	if json.Unmarshal(body, &msg) != nil {
		return nil
	}
	for _, raw := range msg.Parts {
		var p struct {
			Type   string          `json:"type"`
			Output json.RawMessage `json:"output"`
		}
		if json.Unmarshal(raw, &p) != nil {
			return nil
		}
		if p.Type == "file" {
			return nil
		}
		isTool := strings.HasPrefix(p.Type, "tool-")
		if !isTool && p.Type != "dynamic-tool" {
			continue
		}
		out := bytes.TrimSpace(p.Output)
		if len(out) == 0 || string(out) == "null" {
			continue
		}
		if out[0] == '{' {
			var o map[string]json.RawMessage
			if json.Unmarshal(out, &o) != nil {
				return nil
			}
			if _, ok := o["image_base64"]; ok {
				return nil
			}
			if _, ok := o["image_cache_file"]; ok {
				return nil
			}
		}
		if isTool && !strings.HasPrefix(p.Type, "tool-computer-use__") && len(out) > storedToolOutputMax {
			return nil
		}
	}
	norm, err := jsjson.Normalize(body)
	if err != nil || negZero.Match(norm) {
		return nil
	}
	return norm
}

var errRowNotWritten = errors.New("row not written in Go")

// streamRowGo writes the streaming row in Go. It answers false when Node's
// stream op must run instead (nothing was written).
func (t *turn) streamRowGo(msgID string, body []byte) bool {
	if !streamRowInGo() || msgID == "" {
		return false
	}
	db := t.r.DB()
	if db == nil {
		return false
	}
	stored := streamRowBytes(body)
	if stored == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	resp, err := t.r.Bridge.TurnRow(ctx, nodebridge.TurnRowRequest{TurnID: t.p.TurnID, Op: RowTouch})
	if err != nil {
		return false
	}
	t.setInjected(resp.InjectedParts)
	if resp.Aborted {
		// Node's stream op answers the same without writing.
		t.abort()
		return true
	}
	id := t.p.ThreadID + "--" + msgID
	err = func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		res, err := tx.ExecContext(ctx, `UPDATE chat_messages SET message = ? WHERE id = ?
			AND NOT (json_valid(metadata) AND json_extract(metadata, '$.stopped') IS 1)`, string(stored), id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errRowNotWritten
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, id); err != nil {
			return err
		}
		return tx.Commit()
	}()
	if err != nil {
		if !errors.Is(err, errRowNotWritten) {
			log.Printf("[turns] turn %s: stream row in Go: %v (Node writes it)", t.p.TurnID, err)
		}
		return false
	}
	if !t.streamRowLogged {
		t.streamRowLogged = true
		log.Printf("[turn-row] thread %s: stream row %s written in Go", t.p.ThreadID, id)
	}
	return true
}
