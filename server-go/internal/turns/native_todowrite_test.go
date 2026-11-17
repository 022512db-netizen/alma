package turns

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai/jsjson"
)

// todoWrite.ts execute on writeTodos: the stored list and the output.
func TestTodoWriteRun(t *testing.T) {
	todoNow = func() time.Time { return time.Date(2026, 11, 17, 8, 9, 10, 123_456_789, time.UTC) }
	defer func() { todoNow = time.Now }()
	v, _ := jsjson.DecodeString(`{"todos":[{"status":"pending","content":"a","activeForm":"Doing a"},{"content":"b","status":"completed"}]}`)
	in, ok := nativeValidate("TodoWrite", v)
	if !ok {
		t.Fatal("valid input refused")
	}
	var stored []any
	out, err := todoWriteRun(context.Background(), func(_ context.Context, l []any) error { stored = l; return nil }, in)
	if err != nil {
		t.Fatal(err)
	}
	const list = `[{"content":"a","activeForm":"Doing a","status":"pending","updatedAt":"2026-11-17T08:09:10.123Z"},{"content":"b","status":"completed","updatedAt":"2026-11-17T08:09:10.123Z"}]`
	if got := jsjson.MarshalString(stored); got != list {
		t.Fatalf("stored %s", got)
	}
	want := `{"count":2,"todos":` + list + `,"savedAt":"2026-11-17T08:09:10.123Z"}`
	if got := jsjson.MarshalString(out); got != want {
		t.Fatalf("out %s\nwant %s", got, want)
	}

	// An empty list: savedAt is still now.
	v, _ = jsjson.DecodeString(`{"todos":[]}`)
	in, _ = nativeValidate("TodoWrite", v)
	out, err = todoWriteRun(context.Background(), func(context.Context, []any) error { return nil }, in)
	if err != nil || jsjson.MarshalString(out) != `{"count":0,"todos":[],"savedAt":"2026-11-17T08:09:10.123Z"}` {
		t.Fatalf("empty: %s %v", jsjson.MarshalString(out), err)
	}

	// The store failing hands the call to Node.
	_, err = todoWriteRun(context.Background(), func(context.Context, []any) error { return errors.New("down") }, in)
	if !errors.Is(err, errNativeFallback) {
		t.Fatalf("store error: %v", err)
	}
}
