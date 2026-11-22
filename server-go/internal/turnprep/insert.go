package turnprep

// G7 step 4.2e: the turn's insertOptions (prepareTurnRequest
// computeInsertOptions: where the assistant row goes), read from the
// database when turn_run arrives, compared with Node's and adopted when they
// agree. A deferred pre-send compaction recomputes them later in both.

import (
	"bytes"
	"encoding/json"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// RetryInsert is computeInsertOptions for a retry of target (its row's
// parent_id, slot_id, depth and id): the replacement takes its slot.
func RetryInsert(parentID, slotID *string, depth float64, id string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("parentId", strOrNull(parentID))
	if slotID != nil {
		o.Set("slotId", *slotID)
	} else {
		o.Set("slotId", id)
	}
	o.Set("depth", depth)
	o.Set("appendToActivePath", true)
	o.Set("replaceAtMessageId", id)
	return o
}

// AppendInsert is computeInsertOptions for a new reply: after the thread's
// active path (meta: the parsed thread metadata, nil for none).
func AppendInsert(meta any) *jsonx.Object {
	var path []any
	if m, ok := jsonx.AsObject(meta); ok {
		path, _ = m.Val("activePath").([]any)
	}
	o := jsonx.NewObject()
	if len(path) > 0 {
		o.Set("parentId", path[len(path)-1])
	} else {
		o.Set("parentId", nil)
	}
	o.Set("slotId", nil)
	o.Set("depth", float64(len(path)))
	o.Set("appendToActivePath", true)
	return o
}

func strOrNull(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func checkInsert(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "insert options"}
	if q.InsertWhy != "" || q.Insert == nil {
		o.Why = q.InsertWhy
		if o.Why == "" {
			o.Why = "no thread read"
		}
		return o
	}
	a, b := jsonx.Marshal(q.Insert), []byte(p.InsertOptions)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	o.Agrees = true
	p.InsertOptions = json.RawMessage(a) // adopted
	return o
}
