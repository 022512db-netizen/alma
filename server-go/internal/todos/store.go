package todos

import (
	"bytes"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Store is todoState.ts's todosByThread, held by the Go server: the
// per-thread lists POST /api/todos writes, ?threadId= reads, and a Go turn's
// SlashCommand /todo lists. Node keeps a mirror (applyThreadSyncSideEffects
// stores every todo_update it broadcasts) for the turns it runs itself, and
// a list Node writes (a POST Go left to it) reaches this store through the
// same todo_update broadcast (Observe).
type Store struct {
	mu   sync.Mutex
	byID map[string][]any
}

// Set stores todos for threadID; an empty thread id stores nothing, as
// writeTodos's `if (effectiveThreadId)`.
func (s *Store) Set(threadID string, todos []any) {
	if threadID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID == nil {
		s.byID = map[string][]any{}
	}
	s.byID[threadID] = todos
}

// Get is getTodosForThread: the stored list, or an empty one.
func (s *Store) Get(threadID string) []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.byID[threadID]; ok {
		return l
	}
	return []any{}
}

var todoUpdatePrefix = []byte(`{"type":"todo_update",`)

// Observe reads a thread-sync broadcast frame Node sends to every socket
// ({type, data, timestamp}) and stores a todo_update's list.
func (s *Store) Observe(frame []byte) {
	if !bytes.HasPrefix(frame, todoUpdatePrefix) {
		return
	}
	v, err := jsonx.Parse(frame)
	if err != nil {
		return
	}
	f, ok := jsonx.AsObject(v)
	if !ok {
		return
	}
	d, ok := jsonx.AsObject(f.Val("data"))
	if !ok {
		return
	}
	tid, _ := d.Val("threadId").(string)
	list, ok := d.Val("todos").([]any)
	if tid == "" || !ok {
		return
	}
	s.Set(tid, list)
}
