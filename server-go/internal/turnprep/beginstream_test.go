package turnprep

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

func TestBeginStreamCheck(t *testing.T) {
	st := MintStream(true)
	if len(st.UIMessageID) < 12 || string(jsonx.Marshal(st.Answer())) != `{"result":{"uiMessageId":"`+st.UIMessageID+`","traceByGo":true,"turnId":"`+st.TurnID+`"}}` {
		t.Fatalf("answer %s", jsonx.Marshal(st.Answer()))
	}
	msid := "t1--" + st.UIMessageID
	q := &Request{ThreadID: "t1", UIMessageID: st.UIMessageID, TraceByGo: true, RetryKnown: true}
	p := &nodebridge.TurnPrepareResponse{ThreadID: "t1", UIMessageID: st.UIMessageID, MessageStorageID: msid, TraceByGo: true}
	if o := checkBeginStream(q, p); !o.Agrees {
		t.Fatalf("%+v", o)
	}
	q.RetryOf = "t1--old" // a retry replaces at the stream's own row
	if o := checkBeginStream(q, p); o.Agrees {
		t.Fatalf("a retry without a replacement agreed")
	}
	p.RetryReplacementStorageID = &msid
	if o := checkBeginStream(q, p); !o.Agrees {
		t.Fatalf("%+v", o)
	}
	p.UIMessageID = "nodes-own"
	if o := checkBeginStream(q, p); o.Agrees || o.Diff == "" {
		t.Fatalf("Node's own id agreed: %+v", o)
	}
	if o := checkBeginStream(&Request{}, p); o.Why == "" {
		t.Fatalf("nothing minted, still compared: %+v", o)
	}
}
