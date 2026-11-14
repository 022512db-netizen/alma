package threads

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// lockedBuf is a log sink other tests' leftover goroutines may also write to.
type lockedBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *lockedBuf) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

func TestSnapshotFrameFromRegistry(t *testing.T) {
	logs := &lockedBuf{}
	prev := log.Writer()
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	// Controls off: Node's frame, untouched.
	off := &Service{}
	node := `{"type":"generating_snapshot","data":{"ids":["t2","t1"],"compacting":[]}}`
	if got := string(off.snapshotFrame("c0", node)); got != node {
		t.Fatalf("controls off: %s", got)
	}

	reg := &genreg.Registry{}
	s := &Service{ctl: &Controls{Gen: reg}}
	reg.NodeSet("t2")
	reg.NodeSet("t1")
	reg.GoOwn("t1", "u1")
	if got := string(s.snapshotFrame("c1", node)); got != node {
		t.Fatalf("agreeing frame: %s", got)
	}
	if !strings.Contains(logs.String(), "client c1: generating_snapshot served from Go's registry (2 ids, agrees with Node's mirror)") {
		t.Fatalf("no agree log: %s", logs.String())
	}

	// Compacting stays Node's; JS escapes survive the rebuild.
	withC := `{"type":"generating_snapshot","data":{"ids":["t2","t1"],"compacting":["té\"x"]}}`
	if got := string(s.snapshotFrame("c2", withC)); got != withC {
		t.Fatalf("compacting frame: %s", got)
	}
	if strings.Contains(logs.String(), "disagrees") {
		t.Fatalf("unexpected disagreement: %s", logs.String())
	}

	// A different order (or set) is a disagreement: Node's frame goes out.
	logs.Reset()
	other := `{"type":"generating_snapshot","data":{"ids":["t1","t2"],"compacting":[]}}`
	if got := string(s.snapshotFrame("c3", other)); got != other {
		t.Fatalf("disagreeing frame not Node's: %s", got)
	}
	if !strings.Contains(logs.String(), `client c3: generating_snapshot disagrees with Node's mirror (go ["t2","t1"], node ["t1","t2"]): sending Node's`) {
		t.Fatalf("no disagree log: %s", logs.String())
	}

	// Empty registry, empty ids.
	empty := &Service{ctl: &Controls{Gen: &genreg.Registry{}}}
	e := `{"type":"generating_snapshot","data":{"ids":[],"compacting":[]}}`
	if got := string(empty.snapshotFrame("c4", e)); got != e {
		t.Fatalf("empty: %s", got)
	}

	// Anything else is passed through.
	for _, f := range []string{`{"type":"thread_updated","data":{}}`, `{"type":"generating_snapshot","data":1}`, `{"type":"generating_snapshot"`} {
		if got := string(s.snapshotFrame("c5", f)); got != f {
			t.Fatalf("passthrough %s: %s", f, got)
		}
	}
}
