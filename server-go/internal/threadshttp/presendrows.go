package threadshttp

import (
	"context"
	"database/sql"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// PresendRows (G7 step 4.2h) is the rows of prepareTurnRequest's pre-send
// decision input: getActivePathMessages(threadId) as {id, uiId, role,
// metadata: {isCompacted, isCompactionIndicator, liveTurnMessageId, usage}},
// in Node's key order, an undefined value left out as JSON.stringify does.
func PresendRows(ctx context.Context, db *sql.DB, threadID string) ([]any, error) {
	var t *jsonx.Object
	err := readTx(ctx, db, func(tx dbtx) error {
		var err error
		t, err = readThread(tx, threadID, true)
		return err
	})
	if err != nil {
		return nil, notBuilt("read: " + err.Error())
	}
	if t == nil {
		return nil, notBuilt("no thread")
	}
	return PresendRowsOf(t)
}

// PresendRowsOf is PresendRows of a thread read with its active path
// (G454: TurnMessagesResult.Thread).
func PresendRowsOf(t *jsonx.Object) ([]any, error) {
	rows, _ := t.Val("messages").([]any)
	out := make([]any, 0, len(rows))
	for _, v := range rows {
		o, ok := jsonx.AsObject(v)
		if !ok {
			return nil, notBuilt("a row that is not an object")
		}
		r := jsonx.NewObject()
		if id, has := o.Get("id"); has {
			r.Set("id", id)
		}
		msg, _ := jsonx.AsObject(o.Val("message"))
		if msg != nil {
			if id, has := msg.Get("id"); has {
				r.Set("uiId", id)
			}
			if role, has := msg.Get("role"); has {
				r.Set("role", role)
			}
		}
		meta := jsonx.NewObject()
		if m, ok := jsonx.AsObject(o.Val("metadata")); ok {
			for _, k := range []string{"isCompacted", "isCompactionIndicator", "liveTurnMessageId", "usage"} {
				if v, has := m.Get(k); has {
					meta.Set(k, v)
				}
			}
		}
		r.Set("metadata", meta)
		out = append(out, r)
	}
	return out, nil
}
