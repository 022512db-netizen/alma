//go:build contract

package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(row-images): a Go turn's streamed row that carries an image is
// Go's own write (internal/turns/rowimages.go): the tool's image_base64
// moves to gallery_cache as inline-<hash>.<ext> and the output keeps
// image_cache_file, and the row's gallery_images rows are synced in the same
// transaction. The stored row, the gallery rows and the cache file must match
// in node, go and go-proxy mode and with ALMA_NODE_ROW_IMAGES=1. The golden
// is recorded in node mode. The row is read while the turn is held after the
// tool result, so the last write is the streamed one (a turn's final and
// stopped writes are still Node's). The server log proves Go wrote it:
// "[turn-row] thread T: image row R written in Go".

func rowImagesInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_ROW_IMAGES") != "1" && os.Getenv("ALMA_NODE_TURN_ROW") != "1"
}

func TestCtRowImagesGo(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), mcPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	wsp := ctWorkspace(t, c, dir)
	llm := ctLLM(t)
	model := ctVisionProvider(t, c, llm, "custom", "mosshub/deepseek-v4.1-flash", map[string]any{"functionCalling": true, "vision": true})
	tid := str(ctThread(t, c, map[string]any{"model": model, "workspaceId": str(wsp["id"]), "title": "ct row images"})["id"])
	ws := wsDial(t, "/ws/threads")
	r := &b23Rec{t: t, c: c, ws: ws, n: newB22Norm()}
	r.n.add(tid)

	load := mockllm.ToolCall{ID: "call_ri_load", Name: "Read", Args: `{}`}
	read := mockllm.ToolCall{ID: "call_ri_read", Name: "Read", Args: `{"file_path":"shot.png"}`}
	llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult(read.ID) }, mockllm.Reply{Text: "a dot RIEND", Hold: true})
	llm.Once(func(rq *mockllm.Request) bool {
		return rq.Stream && rq.HasToolResult(load.ID) && !rq.HasToolResult(read.ID)
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{read}})
	llm.Once(func(rq *mockllm.Request) bool {
		return rq.Stream && strings.Contains(rq.LastUserText(), "ct-row-images") && !rq.HasToolResult(load.ID)
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{load}})
	mark := generate(t, ws, tid, model, "ct-row-images look at shot.png")
	id := r.waitAssistant(mark, tid)
	label := r.rowLabel(id)
	r.waitAppend(mark, tid, "RIEND")

	// The streamed row with the tool result and the reply's text.
	var stored string
	eventually(t, 15*time.Second, "the image row", func() bool {
		var n int
		if db.QueryRow(`SELECT message FROM chat_messages WHERE id = ?`, id).Scan(&stored) != nil {
			return false
		}
		db.QueryRow(`SELECT COUNT(*) FROM gallery_images WHERE message_id = ?`, id).Scan(&n)
		return strings.Contains(stored, `"image_cache_file"`) && strings.Contains(stored, "RIEND") && n > 0
	})
	data := os.Getenv("ALMA_CT_DATA")
	norm := func(s string) string {
		if data != "" {
			s = strings.ReplaceAll(s, data, "<data>")
		}
		s = strings.ReplaceAll(s, dir, "<dir>")
		return r.n.str(s)
	}
	var msg struct {
		Parts []map[string]json.RawMessage `json:"parts"`
	}
	if err := json.Unmarshal([]byte(stored), &msg); err != nil {
		t.Fatal(err)
	}
	r.line("row " + label)
	for _, p := range msg.Parts {
		var typ string
		json.Unmarshal(p["type"], &typ)
		if typ != "tool-Read" {
			r.line("  part " + typ)
			continue
		}
		r.line("  part " + typ + " state=" + string(p["state"]) + " input=" + norm(string(p["input"])))
		r.line("    output=" + norm(string(p["output"])))
	}
	rows, err := db.Query(`SELECT id, message_id, thread_id, thread_title, part_index, typeof(part_index), media_type, filename, width, height, typeof(width),
		aspect_ratio, typeof(aspect_ratio), file_path, created_at = (SELECT created_at FROM chat_messages WHERE id = ?) FROM gallery_images WHERE message_id = ? ORDER BY part_index`, id, id)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for rows.Next() {
		var gid, mid, gtid, title, mt, idxType, wType, aType string
		var idx int
		var fname, fpath sql.NullString
		var w, h sql.NullInt64
		var aspect sql.NullFloat64
		var sameCreated bool
		if err := rows.Scan(&gid, &mid, &gtid, &title, &idx, &idxType, &mt, &fname, &w, &h, &wType, &aspect, &aType, &fpath, &sameCreated); err != nil {
			t.Fatal(err)
		}
		r.line("  gallery " + strings.Replace(gid, id, label, 1) + " message=" + r.n.str(mid) + " thread=" + r.n.str(gtid) + " title=" + title +
			" index=" + strconv.Itoa(idx) + "/" + idxType + " media=" + mt + " filename=" + nullStr(fname))
		r.line("    width=" + nullInt(w) + " height=" + nullInt(h) + " (" + wType + ") aspect=" + nullFloat(aspect) + " (" + aType + ") file=" + norm(nullStr(fpath)) +
			" created=row: " + boolStr(sameCreated))
		if fpath.Valid {
			files = append(files, fpath.String)
		}
	}
	rows.Close()
	for _, f := range files {
		b, err := os.ReadFile(f)
		r.line("  cache file " + filepath.Base(f) + ": read " + boolStr(err == nil) + ", the PNG's bytes " + boolStr(bytes.Equal(b, mcPNG)))
	}

	smark := tfSend(ws, "stop_generation", map[string]any{"threadId": tid})
	r.settleStopped(smark, tid)

	goldenCompare(t, "row-images-go.golden.txt", r.lines)

	if !b24HasLog(t) {
		return
	}
	has := strings.Contains(b24Log(t), "[turn-row] thread "+tid+": image row "+id+" written in Go")
	if has != rowImagesInGo() {
		t.Errorf("Go wrote the image row = %v, want %v (mode %s, ALMA_NODE_ROW_IMAGES=%q)", has, rowImagesInGo(), ctServer(), os.Getenv("ALMA_NODE_ROW_IMAGES"))
	}
}

func nullStr(v sql.NullString) string {
	if !v.Valid {
		return "null"
	}
	return v.String
}

func nullInt(v sql.NullInt64) string {
	if !v.Valid {
		return "null"
	}
	return strconv.FormatInt(v.Int64, 10)
}

func nullFloat(v sql.NullFloat64) string {
	if !v.Valid {
		return "null"
	}
	return strconv.FormatFloat(v.Float64, 'g', -1, 64)
}
