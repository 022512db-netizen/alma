package turns

// Per-thread single-flight compaction gate (Discord: iamguantik).
// Prevents overlapping compactions and prevents a new turn from reading stale
// uncompacted DB rows (or firing another compaction) while an existing manual
// or automatic compaction is still summarizing and persisting to SQLite.

import (
	"context"
	"sync"
)

var threadCompactionGate = struct {
	mu     sync.Mutex
	active map[string]chan struct{}
}{active: map[string]chan struct{}{}}

// AcquireThreadCompaction waits for any in-flight compaction on threadID to
// finish (respecting ctx), then acquires exclusive compaction ownership for
// threadID until release is called. waited reports whether this call had to
// wait for an earlier in-flight compaction.
func AcquireThreadCompaction(ctx context.Context, threadID string) (release func(), waited bool, err error) {
	if threadID == "" {
		return func() {}, false, nil
	}
	for {
		threadCompactionGate.mu.Lock()
		ch, busy := threadCompactionGate.active[threadID]
		if !busy {
			mine := make(chan struct{})
			threadCompactionGate.active[threadID] = mine
			threadCompactionGate.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() {
					threadCompactionGate.mu.Lock()
					if threadCompactionGate.active[threadID] == mine {
						delete(threadCompactionGate.active, threadID)
					}
					threadCompactionGate.mu.Unlock()
					close(mine)
				})
			}, waited, nil
		}
		threadCompactionGate.mu.Unlock()
		waited = true
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, waited, ctx.Err()
		}
	}
}

// TryAcquireThreadCompaction acquires compaction ownership immediately if none
// is running on threadID; otherwise returns ok=false along with a channel that
// closes when the in-flight compaction finishes.
func TryAcquireThreadCompaction(threadID string) (release func(), waiter <-chan struct{}, ok bool) {
	if threadID == "" {
		return func() {}, nil, true
	}
	threadCompactionGate.mu.Lock()
	defer threadCompactionGate.mu.Unlock()
	if ch, busy := threadCompactionGate.active[threadID]; busy {
		return nil, ch, false
	}
	mine := make(chan struct{})
	threadCompactionGate.active[threadID] = mine
	var once sync.Once
	return func() {
		once.Do(func() {
			threadCompactionGate.mu.Lock()
			if threadCompactionGate.active[threadID] == mine {
				delete(threadCompactionGate.active, threadID)
			}
			threadCompactionGate.mu.Unlock()
			close(mine)
		})
	}, nil, true
}

// WaitThreadCompaction blocks until no compaction is running on threadID
// (respecting ctx). waited reports whether it had to wait.
func WaitThreadCompaction(ctx context.Context, threadID string) (waited bool, err error) {
	if threadID == "" {
		return false, nil
	}
	for {
		threadCompactionGate.mu.Lock()
		ch, busy := threadCompactionGate.active[threadID]
		threadCompactionGate.mu.Unlock()
		if !busy {
			return waited, nil
		}
		waited = true
		select {
		case <-ch:
		case <-ctx.Done():
			return waited, ctx.Err()
		}
	}
}
