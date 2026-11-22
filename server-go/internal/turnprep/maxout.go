package turnprep

// G7 step 4.2f: the turn's maxOutputTokensInGo (prepareTurnRequest's
// TurnMaxOutputTokensRequest, sent when Go's runner works maxOutputTokens
// out), built from the provider row, compared with Node's and adopted when
// they agree.

import (
	"bytes"
	"encoding/json"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// MaxOutRequest is the request for a database provider in Node's key
// order; caps nil leaves capsMaxOutputTokens out (undefined).
func MaxOutRequest(modelID, providerType, effectiveType string, overrideSet bool, caps *float64) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("modelId", modelID)
	o.Set("hasProvider", true)
	o.Set("providerType", providerType)
	o.Set("effectiveProviderType", effectiveType)
	o.Set("overrideSet", overrideSet)
	if caps != nil {
		o.Set("capsMaxOutputTokens", *caps)
	}
	return o
}

func checkMaxOut(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "max output request"}
	switch {
	case len(p.MaxOutputTokensInGo) == 0:
		o.Why = "maxOutputTokens are Node's"
		return o
	case q.MaxOutWhy != "":
		o.Why = q.MaxOutWhy
		return o
	case q.MaxOut == nil:
		o.Why = "no history section"
		return o
	}
	a, b := jsonx.Marshal(q.MaxOut), []byte(p.MaxOutputTokensInGo)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	o.Agrees = true
	p.MaxOutputTokensInGo = json.RawMessage(a) // adopted
	return o
}
