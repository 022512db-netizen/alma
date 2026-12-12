package schema

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

// G444: remove_no_output_notices_v2 runs in Go, as noOutputCleanup.test.ts
// checks it: the notices are spliced out of the chain and the active path,
// everything else is kept; a surrogate escape leaves the step to Node.
func TestG444RemoveNoOutputNotices(t *testing.T) {
	ctx := context.Background()
	seed := func(t *testing.T, n1Text string) string {
		path := filepath.Join(t.TempDir(), "n.db")
		if _, err := Migrate(ctx, path); err != nil {
			t.Fatal(err)
		}
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := db.ExecContext(ctx, q, args...); err != nil {
				t.Fatal(err)
			}
		}
		exec(`DELETE FROM migrations WHERE name = 'remove_no_output_notices_v2'`)
		exec(`INSERT INTO chat_threads (id, title, created_at, updated_at, metadata) VALUES ('t', 't', '', '', ?)`,
			`{"activePath":["u1","a1","n1","n2","r1","a2","u2"],"pinned":true,"n":1.5e21}`)
		personal := `{"personal":{"type":"message","runId":"r","status":"done","title":"herdr · alma"}}`
		add := func(id string, parent any, role, text, meta string) {
			b, _ := json.Marshal(map[string]any{"id": id, "role": role, "parts": []any{map[string]any{"type": "text", "text": text}}})
			msg := string(b)
			if strings.Contains(text, `\u`) {
				msg = `{"id":"` + id + `","role":"` + role + `","parts":[{"type":"text","text":"` + text + `"}]}`
			}
			exec(`INSERT INTO chat_messages (id, thread_id, parent_id, message, timestamp, created_at, updated_at, metadata) VALUES (?, 't', ?, ?, '', '', '', ?)`, id, parent, msg, meta)
		}
		add("u1", nil, "user", "hi", "{}")
		add("a1", "u1", "assistant", "hello", "{}")
		add("n1", "a1", "assistant", n1Text, personal)
		add("n2", "n1", "assistant", "磁盘已满，我先清理空间。 (no output)", `{"personal":{"type":"routine","jobId":"j"}}`)
		add("r1", "n2", "assistant", "Three things happened today.", personal)
		// the model's own streamed reply is not a notice
		add("a2", "r1", "assistant", "(no output)", "{}")
		add("u2", "a2", "user", "好烦啊", "{}")
		exec(`INSERT INTO reference_links (from_uri, to_uri, to_kind, label, thread_id, message_id, slot_id, role, source, created_at) VALUES ('a', 'b', 'k', '', 't', 'n1', '', 'assistant', 'message', '')`)
		return path
	}
	migrate := func(t *testing.T, path string) []string {
		res, err := Migrate(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return res.Pending
	}
	query := func(t *testing.T, path, q string) string {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var a, b *string
			rows.Scan(&a, &b)
			s := "<nil>"
			if a != nil {
				s = *a
			}
			if b != nil {
				s += ">" + *b
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}

	t.Run("spliced", func(t *testing.T) {
		path := seed(t, "（无输出）")
		if p := migrate(t, path); len(p) != 0 {
			t.Fatalf("pending %v", p)
		}
		if got := query(t, path, `SELECT id, parent_id FROM chat_messages ORDER BY rowid`); got != "u1 a1>u1 r1>a1 a2>r1 u2>a2" {
			t.Errorf("chain %s", got)
		}
		if got := query(t, path, `SELECT metadata, NULL FROM chat_threads`); got != `{"activePath":["u1","a1","r1","a2","u2"],"pinned":true,"n":1.5e+21}` {
			t.Errorf("thread %s", got)
		}
		if got := query(t, path, `SELECT count(*), NULL FROM reference_links`); got != "0" {
			t.Errorf("reference links %s", got)
		}
		if got := query(t, path, `SELECT name, NULL FROM migrations WHERE name = 'remove_no_output_notices_v2'`); got != "remove_no_output_notices_v2" {
			t.Errorf("not recorded: %q", got)
		}
	})

	t.Run("surrogate", func(t *testing.T) {
		path := seed(t, `(no output\ud800)`)
		if p := migrate(t, path); strings.Join(p, ",") != "remove_no_output_notices_v2" {
			t.Fatalf("pending %v", p)
		}
		if got := query(t, path, `SELECT count(*), NULL FROM chat_messages`); got != "7" {
			t.Errorf("rows %s", got)
		}
	})
}
