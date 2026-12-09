package herdr

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Drain is ws.send then ws.close: what was queued goes out, then nothing.
// A limit of 0 never skips (the chat socket); another skips past it.
func TestEventQueueDrainLimit(t *testing.T) {
	ctx := context.Background()
	q := NewEventQueueLimit(0)
	big := []byte(strings.Repeat("x", eventsBackedUp))
	if !q.Send(big) || !q.Send([]byte("a")) {
		t.Fatal("skipped with no limit")
	}
	q.Drain()
	if q.Send([]byte("b")) {
		t.Fatal("taken while draining")
	}
	for _, want := range []int{len(big), 1} {
		raw, err := q.Next(ctx)
		if err != nil || len(raw) != want {
			t.Fatal(len(raw), err)
		}
	}
	if _, err := q.Next(ctx); !errors.Is(err, ErrEventsClosed) {
		t.Fatal(err)
	}
	q = NewEventQueueLimit(4)
	if !q.Send([]byte("abcd")) || q.Send([]byte("e")) {
		t.Fatal("limit")
	}
	if q2 := NewEventQueue(); !q2.Send(big[:eventsBackedUp-1]) || !q2.Send([]byte("a")) || q2.Send([]byte("b")) {
		t.Fatal("4 MiB")
	}
}
