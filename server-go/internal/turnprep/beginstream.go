package turnprep

import (
	"fmt"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// Stream (G7 step 4.2i) is the start of a turn's stream as Go mints it:
// beginStream's uiMessageId (databaseService.generateId()'s shape) and
// whether the trace op is Go's (ALMA_NODE_TURN_TRACE != '1'). Node's
// beginStream takes the id from the turn_prompt answer's `stream`; the
// row id (`<threadId>--<uiMessageId>`) and the retry's replacement id
// follow from it.
type Stream struct {
	UIMessageID string
	TraceByGo   bool
}

// MintStream mints a turn's stream start.
func MintStream(traceByGo bool) Stream {
	return Stream{UIMessageID: dbrow.NewID(), TraceByGo: traceByGo}
}

// Answer is the turn_prompt answer's `stream` piece.
func (s Stream) Answer() *jsonx.Object {
	r := jsonx.NewObject()
	r.Set("uiMessageId", s.UIMessageID)
	r.Set("traceByGo", s.TraceByGo)
	o := jsonx.NewObject()
	o.Set("result", r)
	return o
}

// checkBeginStream compares the begin's stream start with Go's: Node took
// Go's id, the row id and the retry's replacement id derive from it, and
// the trace op is where Go says.
func checkBeginStream(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "begin stream"}
	if q.UIMessageID == "" {
		o.Why = "no stream minted"
		return o
	}
	msid := p.ThreadID + "--" + q.UIMessageID
	switch {
	case p.UIMessageID != q.UIMessageID:
		o.Diff = fmt.Sprintf("uiMessageId go %q, node %q", q.UIMessageID, p.UIMessageID)
	case p.MessageStorageID != msid:
		o.Diff = fmt.Sprintf("messageStorageId go %q, node %q", msid, p.MessageStorageID)
	case p.TraceByGo != q.TraceByGo:
		o.Diff = fmt.Sprintf("traceByGo go %v, node %v", q.TraceByGo, p.TraceByGo)
	case q.RetryKnown && !sameRetryReplacement(q.RetryOf, msid, p.RetryReplacementStorageID):
		got := "null"
		if p.RetryReplacementStorageID != nil {
			got = *p.RetryReplacementStorageID
		}
		o.Diff = fmt.Sprintf("retryReplacementStorageId (retryOf %q) node %q", q.RetryOf, got)
	default:
		o.Agrees = true
	}
	return o
}

// sameRetryReplacement: a retry's replacement row is the stream's row,
// any other turn has none.
func sameRetryReplacement(retryOf, msid string, node *string) bool {
	if retryOf == "" {
		return node == nil
	}
	return node != nil && *node == msid
}
