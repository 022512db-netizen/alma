package threads

import (
	"bytes"
	"log"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// snapshotFrame is B27's first reader group moved to Go's registry: a
// client's generating_snapshot (the first frame Node sends it, ws.go) is
// built from genreg — the running threads in activeGenerations' key order —
// and compared byte for byte with the frame Node built from its mirror.
// Both are taken at the same point of the one ordered bridge stream (every
// {op:"gen"} Node sent before the snapshot was applied first), so their
// Node-mirrored threads agree. Node-less Go turns (MarkLocal: G236/G326/…)
// run in Go while Node is awake and are never in Node's activeGenerations,
// so Go compares only its non-local entries against Node's mirror and keeps
// the Node-less entries in the snapshot sent to the client. `compacting`
// stays Node's (compaction is not in the registry). With the controls off
// (TURNS off) Node's frame goes out as is.
func (s *Service) snapshotFrame(clientID, payload string) []byte {
	node := []byte(payload)
	if s.ctl == nil || s.ctl.Gen == nil || !bytes.HasPrefix(node, []byte(`{"type":"generating_snapshot"`)) {
		return node
	}
	v, err := jsonx.Parse(node)
	if err != nil {
		return node
	}
	frame, ok := jsonx.AsObject(v)
	if !ok {
		return node
	}
	dv, _ := frame.Get("data")
	data, ok := jsonx.AsObject(dv)
	if !ok {
		return node
	}
	compacting, _ := data.Get("compacting")
	nodeSubs, hasNodeSubs := data.Get("subagents")
	var goSubs []string
	if s.LiveSubagents != nil {
		goSubs = s.LiveSubagents()
	}
	outSubs, hasOutSubs := nodeSubs, hasNodeSubs
	if len(goSubs) > 0 {
		if merged, ok := mergeSnapshotIDs(nodeSubs, goSubs); ok {
			outSubs, hasOutSubs = merged, len(merged) > 0
		} else if !hasNodeSubs {
			outSubs, hasOutSubs = goSubs, true
		}
	}
	ids, nonLocal, local := s.ctl.Gen.OrderedSplit()
	builtForNode := buildSnapshotFrame(ids, compacting, nodeSubs, hasNodeSubs)
	builtOut := buildSnapshotFrame(ids, compacting, outSubs, hasOutSubs)
	if len(local) == 0 {
		if bytes.Equal(builtForNode, node) {
			log.Printf("[genreg] client %s: generating_snapshot served from Go's registry (%d ids, agrees with Node's mirror)", clientID, len(ids))
			return builtOut
		}
		nodeIDs, _ := data.Get("ids")
		log.Printf("[genreg] client %s: generating_snapshot disagrees with Node's mirror (go %s, node %s): sending Node's", clientID, jsonx.Marshal(ids), jsonx.Marshal(nodeIDs))
		if len(goSubs) > 0 {
			if merged, ok := mergeSnapshotIDs(nodeIDs, nil); ok {
				return buildSnapshotFrame(merged, compacting, outSubs, hasOutSubs)
			}
		}
		return node
	}
	if bytes.Equal(buildSnapshotFrame(nonLocal, compacting, nodeSubs, hasNodeSubs), node) {
		log.Printf("[genreg] client %s: generating_snapshot served from Go's registry (%d ids, %d Node-less, agrees with Node's mirror)", clientID, len(ids), len(local))
		return builtOut
	}
	nodeIDs, _ := data.Get("ids")
	if merged, ok := mergeSnapshotIDs(nodeIDs, local); ok {
		log.Printf("[genreg] client %s: generating_snapshot disagrees with Node's mirror (go-nonlocal %s, node %s): sending Node's + %d Node-less", clientID, jsonx.Marshal(nonLocal), jsonx.Marshal(nodeIDs), len(local))
		return buildSnapshotFrame(merged, compacting, outSubs, hasOutSubs)
	}
	log.Printf("[genreg] client %s: generating_snapshot disagrees with Node's mirror (go %s, node %s): sending Go's (%d Node-less)", clientID, jsonx.Marshal(ids), jsonx.Marshal(nodeIDs), len(local))
	return builtOut
}

func buildSnapshotFrame(ids []string, compacting any, subagents any, hasSubagents bool) []byte {
	outData := jsonx.NewObject()
	outData.Set("ids", ids)
	outData.Set("compacting", compacting)
	if hasSubagents {
		outData.Set("subagents", subagents)
	}
	out := jsonx.NewObject()
	out.Set("type", "generating_snapshot")
	out.Set("data", outData)
	return jsonx.Marshal(out)
}

func mergeSnapshotIDs(nodeIDs any, local []string) ([]string, bool) {
	arr, ok := nodeIDs.([]any)
	if !ok {
		return nil, false
	}
	merged := make([]string, 0, len(arr)+len(local))
	seen := make(map[string]bool, len(arr)+len(local))
	for _, x := range arr {
		id, ok := x.(string)
		if !ok {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	for _, id := range local {
		if !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	return merged, true
}
