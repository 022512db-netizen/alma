package memories

import (
	"context"
	"log"
	"os"
	"sync"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// go-bridge(memory-status): memoryService.isReady() is
// `initialized && !initializationError && rebuild status != rebuilding`.
// The first two are set once, by initialize() in Node's database boot, and
// never change again for that Node process; the third is the rebuild Go
// runs (B70) and hands to Node step by step. So Go asks Node for
// {initialized, error} only until Node says initialized with no error,
// keeps that for the life of the Node child it heard it from, and answers
// the rebuild half from the progress it last handed to Node.
//
// It still asks Node every time when:
//   - ALMA_NODE_MEMORY_STATUS=1 (Go's env, the kill switch);
//   - the rebuild is not Go's: no Rebuild wiring, the memories group not
//     served by Go (go-proxy, or the group switched off), or a rebuild Go
//     handed to Node (Rebuild.nodeOwned): Node's own rebuildEmbeddings
//     then moves the rebuild state Go does not see.

// Readiness answers memoryService.isReady() and getStatus()'s Node half.
type Readiness struct {
	// Ask is nodebridge.MemoryState; NodeReady is nodebridge.MemoryReady
	// (the answer while the rebuild is not Go's).
	Ask       func(ctx context.Context) (*nodebridge.MemoryStatus, error)
	NodeReady func(ctx context.Context) (bool, error)
	// Epoch names the Node child an answer came from (nodechild's
	// Starts): a restarted Node initializes again.
	Epoch func() int
	// Rebuild is the Go rebuild whose state the ready answer reads.
	Rebuild *Rebuild

	once sync.Once
	off  bool

	mu      sync.Mutex
	latched bool
	epoch   int
}

func (rd *Readiness) killed() bool {
	rd.once.Do(func() { rd.off = os.Getenv("ALMA_NODE_MEMORY_STATUS") == "1" })
	return rd.off
}

// State is getStatus()'s initialized and error: from the latch while the
// Node child that said "initialized, no error" is still the one running,
// else from Node.
func (rd *Readiness) State(ctx context.Context) (*nodebridge.MemoryStatus, error) {
	if rd.killed() || rd.Epoch == nil {
		return rd.Ask(ctx)
	}
	e := rd.Epoch()
	rd.mu.Lock()
	if rd.latched && rd.epoch == e {
		rd.mu.Unlock()
		return &nodebridge.MemoryStatus{Initialized: true}, nil
	}
	rd.mu.Unlock()
	log.Printf("[GoMemoryStatus] asked Node (child %d)", e)
	st, err := rd.Ask(ctx)
	if err != nil {
		return nil, err
	}
	if st.Initialized && st.Error == nil {
		rd.mu.Lock()
		if !rd.latched || rd.epoch != e {
			log.Printf("[GoMemoryStatus] Node's memory service is initialized (child %d); readiness answered in Go", e)
		}
		rd.latched, rd.epoch = true, e
		rd.mu.Unlock()
	}
	return st, nil
}

// Ready is memoryService.isReady().
func (rd *Readiness) Ready(ctx context.Context) (bool, error) {
	if rd.killed() || rd.Epoch == nil || !rd.Rebuild.goOwned() {
		return rd.NodeReady(ctx)
	}
	st, err := rd.State(ctx)
	if err != nil {
		return false, err
	}
	return st.Initialized && st.Error == nil && !rd.Rebuild.nodeSeesRebuilding(), nil
}
