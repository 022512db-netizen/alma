package turns

import (
	"log"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// goToolOverhead (G7 step 2) prices the turn's tool definitions in Go
// (turnprep.PriceTools) and compares them with the entries Node's prepare
// sent (compactOverheadForWire), logging [GoPrepare] agrees / mismatch.
// It returns Go's entries for the overhead model when Go priced every tool
// Node priced (the same names), else nil (Node's entries stay). Off under ALMA_NODE_GEN_PREPARE=1 (and
// _OWNER, _REGISTRY), or when Node sent no selectedTools.
func goToolOverhead(p *nodebridge.TurnPrepareResponse) []overheadTool {
	if p.CompactOverhead == nil || p.CompactOverhead.Tools == nil || !turnprep.Enabled() {
		return nil
	}
	who := p.ThreadID
	if who == "" {
		who = p.TurnID
	}
	goTools, why := turnprep.PriceTools(p.Tools)
	if goTools == nil {
		log.Printf("[GoPrepare] thread %s: tool overhead not priced in Go (%s)", who, why)
		return nil
	}
	node, ok := turnprep.NodeToolEntries(*p.CompactOverhead.Tools)
	if !ok {
		log.Printf("[GoPrepare] mismatch tool overhead, thread %s: Node's entries are not [name, units, cjk]", who)
		return nil
	}
	if diff := turnprep.CompareTools(goTools, node); diff != "" {
		log.Printf("[GoPrepare] mismatch tool overhead, thread %s: %s", who, diff)
	} else {
		log.Printf("[GoPrepare] thread %s: tool overhead agrees with Go (%d tools)", who, len(goTools))
	}
	if !turnprep.SameToolNames(goTools, node) {
		return nil
	}
	out := make([]overheadTool, len(goTools))
	for i, t := range goTools {
		out[i] = overheadTool{name: t.Name, units: t.Units, cjk: t.CJK}
	}
	return out
}
