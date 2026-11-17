package turns

// TodoWrite in a Go turn: todoWrite.ts's execute. The list is built here
// (the fields kept, one timestamp) and handed to the per-thread store
// (todoState.ts writeTodos: store it, broadcast todo_update) through the
// todos op Go's POST /api/todos uses (B79).

import (
	"context"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TodosBridge stores a thread's list and broadcasts it (op "set").
type TodosBridge interface {
	Todos(ctx context.Context, op string, threadID any, todos []any) ([]any, error)
}

// todoNow is writeTodos' clock (tests pin it).
var todoNow = time.Now

// todoWriteRun is the tool's execute on zod's parsed input.
func todoWriteRun(ctx context.Context, store func(context.Context, []any) error, in *jsjson.Object) (any, error) {
	v, _ := in.Get("todos")
	items, ok := v.([]any)
	if !ok {
		return nil, errNativeFallback
	}
	stamp := jsISOTime(todoNow())
	list := make([]any, len(items))
	for i, it := range items {
		src, ok := it.(*jsjson.Object)
		if !ok {
			return nil, errNativeFallback
		}
		o := jsjson.NewObject()
		content, _ := src.Get("content")
		status, _ := src.Get("status")
		o.Set("content", content)
		// {activeForm: undefined} is dropped by JSON, as Node's is.
		if af, has := src.Get("activeForm"); has && !jsjson.IsUndefined(af) {
			o.Set("activeForm", af)
		}
		o.Set("status", status)
		o.Set("updatedAt", stamp)
		list[i] = o
	}
	if err := store(ctx, list); err != nil {
		return nil, errNativeFallback
	}
	out := jsjson.NewObject()
	out.Set("count", float64(len(list)))
	out.Set("todos", list)
	// stored[0]?.updatedAt ?? new Date().toISOString(): the same stamp.
	out.Set("savedAt", stamp)
	return out, nil
}

func (t *turn) nativeTodoWrite(ctx context.Context, tb TodosBridge, in *jsjson.Object) (any, error) {
	var tid any
	if t.p.ThreadID != "" {
		tid = t.p.ThreadID
	}
	return todoWriteRun(ctx, func(c context.Context, list []any) error {
		_, err := tb.Todos(c, "set", tid, list)
		return err
	}, in)
}
