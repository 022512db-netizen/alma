package turnprep

// G7 step 4.2h: the pre-send compaction's wire (presendInGo: the decision's
// inputs, the summary model, the archive, the model), compared with Node's
// and adopted when they agree. Go builds the thread, the active path's rows,
// the system prompt (the composed head: prepare reads it right after the
// references), the fixed overhead (estimateTokensFromText of that prompt
// plus the tool definitions' estimate), the window, the threshold and the
// kept messages (4.2d's), the archive and the model string. Borrowed from
// Node's wire, as Node runtime state or estimates over the AI SDK tool
// objects: toolDefinitionTokens, wireRatio, thrash and the summary model
// block (goModelAdmission and the subagent model flags).

import (
	"bytes"
	"encoding/json"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/acpsession"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// PresendBorrowed are the wire's fields an adopted wire takes from Node's.
var PresendBorrowed = []string{"decide.toolDefinitionTokens", "decide.wireRatio", "decide.thrash", "summary"}

// PresendInputs is what Go reads for the wire when turn_prompt comes in.
type PresendInputs struct {
	Rows           []any
	Model          string
	ArchiveRoot    string
	ArchiveEnabled bool
}

// ArchiveRoot is compactionArchiveRoot() under home.
func ArchiveRoot(home string) string {
	return filepath.Join(home, ".config", "alma", "compaction-archive")
}

// orNumber is `v || d` for a settings number.
func orNumber(v any, d float64) any {
	if jsonx.Truthy(v) {
		return v
	}
	return d
}

// buildPresend is Go's wire over Node's (its borrowed fields kept), or why
// Go has none.
func buildPresend(q *Request, node *jsonx.Object) (*jsonx.Object, string) {
	switch {
	case q.Presend == nil:
		if q.PresendWhy != "" {
			return nil, q.PresendWhy
		}
		return nil, "no history section"
	case q.HeadWhy != "" || q.Head == nil:
		return nil, "head not composed"
	case q.Compact == nil || q.Compact.Settings == nil || q.Compact.Window == nil:
		return nil, "auto compact settings or window not built"
	}
	nd, ok := jsonx.AsObject(node.Val("decide"))
	if !ok {
		return nil, "no decide block"
	}
	tdt, ok := nd.Val("toolDefinitionTokens").(float64)
	if !ok {
		return nil, "tool definition tokens not a number"
	}
	sys := q.Head.SystemPrompt
	d := jsonx.NewObject()
	d.Set("threadId", q.ThreadID)
	d.Set("rows", q.Presend.Rows)
	d.Set("systemPrompt", sys)
	d.Set("toolDefinitionTokens", tdt)
	d.Set("fixedOverheadTokens", float64(acpsession.EstimateTokens(sys))+tdt)
	d.Set("contextWindow", *q.Compact.Window)
	d.Set("threshold", orNumber(q.Compact.Settings.Val("threshold"), 80))
	d.Set("configuredKeepRecentMessages", orNumber(q.Compact.Settings.Val("keepRecentMessages"), 4))
	for _, k := range []string{"wireRatio", "thrash"} {
		if v, has := nd.Get(k); has {
			d.Set(k, v)
		}
	}
	w := jsonx.NewObject()
	w.Set("decide", d)
	if v, has := node.Get("summary"); has {
		w.Set("summary", v)
	}
	a := jsonx.NewObject()
	a.Set("root", q.Presend.ArchiveRoot)
	a.Set("enabled", q.Presend.ArchiveEnabled)
	w.Set("archive", a)
	w.Set("model", q.Presend.Model)
	return w, ""
}

func checkPresend(q *Request, p *nodebridge.TurnPrepareResponse) Outcome {
	o := Outcome{Part: "presend"}
	v, err := jsonx.Parse(p.PresendInGo)
	node, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		o.Why = "bad presendInGo"
		return o
	}
	w, why := buildPresend(q, node)
	if w == nil {
		o.Why = why
		return o
	}
	a, b := jsonx.Marshal(w), jsonx.Marshal(node)
	if !bytes.Equal(a, b) {
		o.Diff = firstDiff(a, b)
		return o
	}
	o.Agrees = true
	p.PresendInGo = json.RawMessage(a) // adopted
	return o
}
