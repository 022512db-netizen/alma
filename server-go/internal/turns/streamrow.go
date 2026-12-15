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
// The reasoning-end write (reasoningEnded) adds the reasoningDuration
// metadata write after the row's (rowlocal.go's store, G7 (d) step 2; Node's
// op under ALMA_NODE_GEN_LOCAL_ROW=1 or for a row that is not the turn's
// bubble).
//
// Everything else stays Node's `stream` op, unchanged:
//   - a row with images (a file part, or a tool output holding
//     image_base64 / image_cache_file) that rowimages.go cannot reproduce
//     (it handles the rest: persistUIMessageImages and the gallery rows);
//   - a tool-* output (computer-use excepted) that truncateFieldForStorage
//     cuts (storageCuts; under 50,000 bytes none of its cuts can apply, as
//     UTF-8 bytes are never fewer than UTF-16 units). A Node-less turn cuts
//     it in Go instead (rowPlan);
//   - a -0 number anywhere (JSON.stringify writes 0, Go -0; normalized to 0
//     in Go on a Node-less turn);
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
	"math"
	"os"
	"strings"
	"time"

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

// streamRowBytes is the text Node's stream op would store for body, or nil
// when the snapshot needs one of Node's transforms (see the file comment).
func streamRowBytes(body []byte) []byte {
	norm, images := streamRowPlan(body)
	if images {
		return nil
	}
	return norm
}

// streamRowPlan is the normalized snapshot and whether it carries images
// (a file part, or a tool output with image_base64 / image_cache_file), which
// persistUIMessageImages and the gallery sync handle (rowimages.go). nil:
// Node's stream op writes it.
func streamRowPlan(body []byte) (norm []byte, images bool) { return planRow(body, false, false) }

// planRow is streamRowPlan; cut: body is truncateMessageForStorage's output
// already, whose cut fields keep their suffix past the bound; nodeLess:
// normalize -0/non-finite numbers in Go instead of declining to Node.
func planRow(body []byte, cut, nodeLess bool) (norm []byte, images bool) {
	var msg struct {
		Parts []json.RawMessage `json:"parts"`
	}
	if json.Unmarshal(body, &msg) != nil {
		return nil, false
	}
	for _, raw := range msg.Parts {
		var p struct {
			Type   string          `json:"type"`
			Output json.RawMessage `json:"output"`
		}
		if json.Unmarshal(raw, &p) != nil {
			return nil, false
		}
		if p.Type == "file" {
			images = true
			continue
		}
		isTool := strings.HasPrefix(p.Type, "tool-")
		if !isTool && p.Type != "dynamic-tool" {
			continue
		}
		out := bytes.TrimSpace(p.Output)
		if len(out) == 0 || string(out) == "null" {
			continue
		}
		// truncateFieldForStorage leaves an image output whole.
		exempt := false
		if out[0] == '{' {
			var o map[string]json.RawMessage
			if json.Unmarshal(out, &o) != nil {
				return nil, false
			}
			b64, hasB64 := o["image_base64"]
			if _, ok := o["image_cache_file"]; ok || hasB64 {
				images = true
			}
			exempt = hasB64 && len(b64) > 0 && b64[0] == '"' && string(o["is_image"]) == "true"
		}
		if !cut && isTool && !exempt && !strings.HasPrefix(p.Type, "tool-computer-use__") && len(out) > storedToolOutputMax && storageCuts(out) {
			return nil, false
		}
	}
	v, err := jsjson.Decode(body)
	if err != nil {
		return nil, false
	}
	if nodeLess {
		v = sanitizeNodeLessJSON(v)
	} else if hasNegZero(v) {
		return nil, false
	}
	norm, err = jsjson.Marshal(v)
	if err != nil {
		return nil, false
	}
	return norm, images
}

// hasNegZero reports whether a decoded JSON value holds an actual IEEE-754
// negative-zero number (never matching text inside string literals).
func hasNegZero(v any) bool {
	switch x := v.(type) {
	case float64:
		return x == 0 && math.Signbit(x)
	case *jsjson.Object:
		if x == nil {
			return false
		}
		for _, k := range x.Keys() {
			if val, ok := x.Get(k); ok && hasNegZero(val) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if hasNegZero(e) {
				return true
			}
		}
	}
	return false
}

// sanitizeNodeLessJSON matches JS JSON.stringify on numeric edge cases
// (-0 -> 0, NaN/±Inf -> null) so a Node-less turn never declines to ErrNodeLess.
func sanitizeNodeLessJSON(v any) any {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil
		}
		if x == 0 && math.Signbit(x) {
			return 0.0
		}
		return x
	case *jsjson.Object:
		if x == nil {
			return nil
		}
		for _, k := range x.Keys() {
			if val, ok := x.Get(k); ok {
				x.Set(k, sanitizeNodeLessJSON(val))
			}
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = sanitizeNodeLessJSON(e)
		}
		return x
	}
	return v
}

// storageCuts reports whether truncateFieldForStorage would change this
// tool output (true when it cannot tell). Its bound is per field: a string
// over 50,000 UTF-16 units, one of its six keys over that, or the whole
// object over twice that. An object over 50,000 bytes that none of those
// match is stored whole, as widgetReadme's {guidelines} (73 KB for the
// diagram module) is: declining it put every later write of a Node-less
// turn on a Node that holds no side of it, and only the reasoning stayed
// (email feedback 2026-12-13, a flowchart drawn with widgetReadme).
func storageCuts(out []byte) bool {
	v, err := jsjson.Decode(out)
	if err != nil {
		return true
	}
	_, changed := (&subagentStream{}).truncateField(v)
	return changed
}

var errRowNotWritten = errors.New("row not written in Go")

// rowPlan is streamRowPlan for this turn's rows. A Node-less turn has no
// Node to hand a row Go declines to, so a tool output over the storage
// bound is cut here as truncateMessageForStorage cuts it (the spill file
// and its pointer too) and the cut row planned again (Discord: flydreamu2 —
// a 340 KB file read in pages put every later write of the turn on Node,
// which answered "Node holds no side of this turn", and the reply vanished
// at finalize).
func (t *turn) rowPlan(body []byte) ([]byte, bool) {
	nl := t.nodeLess()
	norm, images := planRow(body, false, nl)
	if norm != nil || !nl {
		return norm, images
	}
	if cut, ok := t.truncatedForStorage(body); ok {
		return planRow(cut, true, true)
	}
	return planRow(body, true, true)
}

// truncatedForStorage is truncateMessageForStorage over a row's JSON; ok
// false when nothing was cut.
func (t *turn) truncatedForStorage(body []byte) ([]byte, bool) {
	v, err := jsjson.Decode(body)
	if err != nil {
		return nil, false
	}
	msg, isObj := v.(*jsjson.Object)
	if !isObj {
		return nil, false
	}
	overflow := t.p.NativeTools != nil && t.p.NativeTools.Overflow
	s := &subagentStream{spill: &resultCleaner{tool: "storage", dir: t.p.OverflowDir, spill: overflow}}
	cut := s.truncateMessage(msg)
	if cut == msg {
		return nil, false
	}
	b, err := jsjson.Marshal(cut)
	if err != nil {
		return nil, false
	}
	return b, true
}

// streamRowGo writes the streaming row in Go. It answers false when Node's
// stream op must run instead (nothing was written).
func (t *turn) streamRowGo(msgID string, body []byte, ended bool) bool {
	if !streamRowInGo() || msgID == "" {
		return false
	}
	db := t.r.DB()
	if db == nil {
		return false
	}
	// G7 (d) step 2: the reasoning-end write's reasoningDuration is the local
	// row store's (rowlocal.go), for the turn's own bubble only (Node's op
	// reads attempt.messageStorageId).
	var rows TurnRowStore
	var secs *float64
	if ended {
		if rows = t.localRows(); rows == nil || t.p.ThreadID+"--"+msgID != t.storageID {
			return false
		}
		secs = totalAnnotatedReasoningSeconds(body)
	}
	stored, images := t.rowPlan(body)
	if stored == nil {
		return false
	}
	if images && !rowImagesInGo() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), bridgeCallTimeout)
	defer cancel()
	if t.skipTouch() {
		// go-bridge(turn-touch): Node pushed no abort and no injected part.
		if t.isAborted() {
			return true
		}
	} else {
		t.touching()
		resp, err := t.turnRow(ctx, nodebridge.TurnRowRequest{TurnID: t.p.TurnID, Op: RowTouch})
		if err != nil {
			t.mu.Lock()
			t.lastTouch = time.Time{}
			t.mu.Unlock()
			return false
		}
		t.setInjected(resp.InjectedParts)
		if resp.Aborted {
			// Node's stream op answers the same without writing.
			t.abort()
			return true
		}
	}
	// The cache files are written once the turn is known live, as Node's op
	// does after its abort gate; a row Go cannot reproduce goes to Node.
	var img *imageRow
	if images {
		img = t.r.prepareImageRowFor(stored, t.nodeLess())
		if img == nil {
			if !t.nodeLess() {
				return false
			}
		} else {
			stored = img.stored
		}
	}
	id := t.p.ThreadID + "--" + msgID
	err := func() error {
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
		if img != nil {
			if err := img.syncGallery(ctx, tx, t.p.ThreadID, id); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `DELETE FROM gallery_images WHERE message_id = ?`, id); err != nil {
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
	if secs != nil && !rows.MarkReasoningDuration(ctx, id, *secs) {
		if !t.nodeLess() {
			// The row is written; Node's op redoes it and writes the metadata.
			return false
		}
		log.Printf("[turns] turn %s: reasoningDuration metadata update skipped for %s (row already written)", t.p.TurnID, id)
	}
	if ended && !t.endedRowLogged {
		t.endedRowLogged = true
		log.Printf("[turn-row] thread %s: reasoning-end row %s written in Go", t.p.ThreadID, id)
	}
	if img != nil && !t.imageRowLogged {
		t.imageRowLogged = true
		log.Printf("[turn-row] thread %s: image row %s written in Go", t.p.ThreadID, id)
	}
	if !t.streamRowLogged {
		t.streamRowLogged = true
		log.Printf("[turn-row] thread %s: stream row %s written in Go", t.p.ThreadID, id)
	}
	return true
}
