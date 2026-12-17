package turns

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/store"
)

type noopThreadEvents struct{}

func (noopThreadEvents) Broadcast(context.Context, string, any, []string) error { return nil }
func (noopThreadEvents) Fence(context.Context) error                            { return nil }

func TestNodeLessPresendSkipsNodePushWhenUpstreamDown(t *testing.T) {
	db, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	tr := nodeLessTurn(t, db, t.TempDir())
	tr.p.ThreadID = "th-nl-presend"
	tr.p.HistoryInGo = json.RawMessage(`{"messages":[]}`)
	tr.p.PresendInGo = json.RawMessage(`{}`)
	tr.r.Threads = noopThreadEvents{}
	pushCalled := false
	tr.r.PushCall = func(context.Context, string, any, any) error {
		pushCalled = true
		return errors.New("nodebridge: effect not pushed: wshub: upstream is not connected")
	}

	release, _, ok := TryAcquireThreadCompaction(tr.p.ThreadID)
	if !ok {
		t.Fatal("TryAcquireThreadCompaction failed")
	}
	go func() {
		time.Sleep(15 * time.Millisecond)
		release()
	}()

	if err := tr.presend(); err != nil {
		t.Fatalf("presend() on Node-less turn returned error: %v", err)
	}
	if pushCalled {
		t.Fatal("presend() called PushCall on Node-less turn")
	}
}
