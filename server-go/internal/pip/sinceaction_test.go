package pip

import (
	"context"
	"testing"
	"time"
)

func TestSinceAction(t *testing.T) {
	r := newRig(t)
	r.mu.Lock()
	r.enabled = false
	r.mu.Unlock()
	if d := r.svc.SinceAction(); d != time.Duration(1<<63-1) {
		t.Fatal(d)
	}
	r.svc.NoteActivity(context.Background(), Activity{})
	r.advance(1500 * time.Millisecond)
	if d := r.svc.SinceAction(); d != 1500*time.Millisecond {
		t.Fatal(d)
	}
}
