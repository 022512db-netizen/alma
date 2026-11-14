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
// {op:"gen"} Node sent before the snapshot was applied first), so they
// agree; when they do Go's frame is sent, else Node's, with a log line that
// names the difference. `compacting` stays Node's (compaction is not in the
// registry). With the controls off (TURNS off) Node's frame goes out as is.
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
	ids := s.ctl.Gen.Ordered()
	outData := jsonx.NewObject()
	outData.Set("ids", ids)
	outData.Set("compacting", compacting)
	out := jsonx.NewObject()
	out.Set("type", "generating_snapshot")
	out.Set("data", outData)
	built := jsonx.Marshal(out)
	if bytes.Equal(built, node) {
		log.Printf("[genreg] client %s: generating_snapshot served from Go's registry (%d ids, agrees with Node's mirror)", clientID, len(ids))
		return built
	}
	nodeIDs, _ := data.Get("ids")
	log.Printf("[genreg] client %s: generating_snapshot disagrees with Node's mirror (go %s, node %s): sending Node's", clientID, jsonx.Marshal(ids), jsonx.Marshal(nodeIDs))
	return node
}
