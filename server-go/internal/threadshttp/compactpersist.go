package threadshttp

// go-bridge(compactpersist): persistCompactionResult's writes in Go
// (server.ts persistCompactionWrites). Node plans the marks
// (planCompactionMarks) and builds the indicator row as goRowInsert does;
// Go writes every updateMessageMetadata merge and the indicator's addMessage
// (msgtree: insert, chronology, updated_at, activePath append) in ONE
// SQLite transaction, so a thread switch never sees rows marked compacted
// without the summary that replaces them (CLAUDE.md rule 9). Node then runs
// the post-commit indexing and the broadcasts from the committed rows, as
// before.
//
// Node keeps the writes (nothing is written here) for a body with a lone
// surrogate, a row whose columns hold one, a metadata or usage value the
// spreads would read differently (a string, an array), a patch that carries
// usage, an indicator row that already exists, and any failed write.

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/msgtree"
)

const (
	// CompactPersistPath is the endpoint Node posts a compaction's writes to.
	CompactPersistPath = "/__alma_go/compact/persist"
	// CompactPersistEnv tells the Node child Go writes them.
	CompactPersistEnv = "ALMA_GO_COMPACT_PERSIST_URL"
)

// CompactPersistEnabled is false under ALMA_NODE_COMPACT_PERSIST=1 or
// ALMA_NODE_COMPACT=1.
func CompactPersistEnabled() bool {
	return os.Getenv("ALMA_NODE_COMPACT_PERSIST") != "1" && os.Getenv("ALMA_NODE_COMPACT") != "1"
}

// CompactPersistChildEnv sets CompactPersistEnv to base+CompactPersistPath
// (drops it under the kill switch).
func CompactPersistChildEnv(env []string, base string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, CompactPersistEnv+"=") {
			out = append(out, kv)
		}
	}
	if CompactPersistEnabled() && base != "" {
		out = append(out, CompactPersistEnv+"="+strings.TrimRight(base, "/")+CompactPersistPath)
	}
	return out
}

type compactPersistBody struct {
	ThreadID string `json:"threadId"`
	Marks    []struct {
		ID    string          `json:"id"`
		Patch json.RawMessage `json:"patch"`
	} `json:"marks"`
	Indicator msgtree.Request `json:"indicator"`
}

// ServeCompactPersist answers {"result":{"timeClues":[ids]}} once the
// transaction committed (timeClues: the marked rows that are a user
// participation, for updateMessageMetadata's indexMessageTimeClues), else
// {"fallback":why} with nothing written.
func (s *Service) ServeCompactPersist(w http.ResponseWriter, r *http.Request) {
	answer := func(k string, v any) {
		o := jsonx.NewObject()
		o.Set(k, v)
		httpx.JSON(w, r, http.StatusOK, o)
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
	if err != nil {
		answer("fallback", "read")
		return
	}
	if loneEscape.Match(raw) {
		answer("fallback", "surrogate")
		return
	}
	var body compactPersistBody
	if err := json.Unmarshal(raw, &body); err != nil || body.ThreadID == "" || body.Indicator.ThreadID != body.ThreadID {
		answer("fallback", "body")
		return
	}
	db, err := s.db()
	if err != nil {
		answer("fallback", "no database")
		return
	}
	clues, err := persistCompaction(r.Context(), db, &body)
	if err != nil {
		answer("fallback", err.Error())
		return
	}
	log.Printf("[compactpersist] thread %s: %d row(s) marked and indicator %s inserted in Go, one transaction", body.ThreadID, len(body.Marks), body.Indicator.Row.ID)
	res := jsonx.NewObject()
	ids := make([]any, 0, len(clues))
	for _, id := range clues {
		ids = append(ids, id)
	}
	res.Set("timeClues", ids)
	answer("result", res)
}

// persistCompaction writes the marks and the indicator in one transaction.
func persistCompaction(ctx context.Context, db *sql.DB, body *compactPersistBody) ([]string, error) {
	ids := make([]string, 0, len(body.Marks))
	patches := make([]*jsonx.Object, 0, len(body.Marks))
	for _, m := range body.Marks {
		v, err := jsonx.Parse(m.Patch)
		if err != nil || m.ID == "" {
			return nil, errDefer
		}
		p, ok := jsonx.AsObject(v)
		if !ok || p.Has("usage") {
			return nil, errDefer
		}
		ids = append(ids, m.ID)
		patches = append(patches, p)
	}
	var clues []string
	err := writeTx(ctx, db, func(tx *sql.Tx) error {
		if bad, err := surrogateCols(tx, ids); err != nil || bad {
			return errDefer
		}
		for i, id := range ids {
			row, err := messagesTable.One(tx, `WHERE "id" = ?`, id)
			if err != nil {
				return errDefer
			}
			if row == nil {
				continue // updateMessageMetadata of a missing row writes nothing
			}
			meta, ok := spreadBase(row.Val("metadata"))
			if !ok {
				return errDefer
			}
			for _, k := range patches[i].Keys() {
				meta.Set(k, patches[i].Val(k))
			}
			if u := meta.Val("usage"); jsonx.Truthy(u) {
				uo, ok := jsonx.AsObject(u)
				if !ok {
					return errDefer // {...usage} of a string or an array
				}
				meta.Set("usage", uo.Clone())
			}
			if _, err := tx.ExecContext(ctx, `UPDATE "chat_messages" SET "metadata" = ?, "updated_at" = ? WHERE "chat_messages"."id" = ?`,
				string(jsonx.Marshal(meta)), dbrow.Now(), id); err != nil {
				return err
			}
			row.Set("metadata", meta)
			user, err := userParticipation(row)
			if err != nil {
				return err
			}
			if user {
				clues = append(clues, id)
			}
		}
		return msgtree.InsertTx(ctx, tx, body.Indicator)
	})
	if err != nil {
		return nil, err
	}
	return clues, nil
}

// PersistCompactionBody (request build R7a) is ServeCompactPersist for the
// Go runner's own pre-send compaction: raw is compact-persist.ts's body; the
// answer is the time-clue ids once the transaction committed, else an error
// with nothing written (the runner hands the writes to Node).
func PersistCompactionBody(ctx context.Context, db *sql.DB, raw []byte) ([]string, error) {
	if !CompactPersistEnabled() {
		return nil, errDefer
	}
	if loneEscape.Match(raw) {
		return nil, errDefer
	}
	var body compactPersistBody
	if err := json.Unmarshal(raw, &body); err != nil || body.ThreadID == "" || body.Indicator.ThreadID != body.ThreadID {
		return nil, errDefer
	}
	clues, err := persistCompaction(ctx, db, &body)
	if err == nil {
		log.Printf("[compactpersist] thread %s: %d row(s) marked and indicator %s inserted in Go, one transaction", body.ThreadID, len(body.Marks), body.Indicator.Row.ID)
	}
	return clues, err
}
