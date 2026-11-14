package turns

import (
	"iter"
	"log"
	"strings"

	"github.com/yetone/alma/server-go/ai"
)

// repairUIMessageChunks is uiMessageChunkRepair.ts: readUIMessageStream
// fails a whole reply on a text/reasoning delta or end for a part that was
// never started (or was already closed by its end or a step boundary), which
// some OpenAI-compatible relays produce. Open the part on its first orphan
// delta and drop end chunks for parts that are not open.
func repairUIMessageChunks(src iter.Seq2[ai.UIMessageChunk, error]) iter.Seq2[ai.UIMessageChunk, error] {
	return func(yield func(ai.UIMessageChunk, error) bool) {
		open := map[string]map[string]bool{"text": {}, "reasoning": {}}
		for c, err := range src {
			if err != nil {
				if !yield(c, err) {
					return
				}
				continue
			}
			if c.Type == "finish-step" {
				// The SDK forgets every active part at a step boundary.
				open["text"] = map[string]bool{}
				open["reasoning"] = map[string]bool{}
				if !yield(c, nil) {
					return
				}
				continue
			}
			drop := false
		kinds:
			for _, kind := range []string{"text", "reasoning"} {
				// Node: typeof chunk.id === 'string' — every Go text/reasoning
				// chunk carries one; data-* chunks never match these prefixes.
				if !strings.HasPrefix(c.Type, kind+"-") {
					continue
				}
				ids := open[kind]
				switch c.Type[len(kind)+1:] {
				case "start":
					ids[c.ID] = true
				case "delta":
					if !ids[c.ID] {
						log.Printf("[StreamRepair] %s-delta for unopened part %q — opening it", kind, c.ID)
						ids[c.ID] = true
						if !yield(ai.UIMessageChunk{Type: kind + "-start", ID: c.ID}, nil) {
							return
						}
					}
				case "end":
					if !ids[c.ID] {
						log.Printf("[StreamRepair] dropping %s-end for unopened part %q", kind, c.ID)
						drop = true
					}
					delete(ids, c.ID)
				}
				break kinds
			}
			if drop {
				continue
			}
			if !yield(c, nil) {
				return
			}
		}
	}
}
