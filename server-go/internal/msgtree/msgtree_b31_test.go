package msgtree

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// TestUpdateMetadata (B31): fn's update merged over the metadata the
// transaction read (an existing key keeps its place), the activePath filter,
// updated_at; is_generating set or fn's ErrDefer write nothing.
func TestUpdateMetadata(t *testing.T) {
	goal := func(cur *jsonx.Object) (*jsonx.Object, error) {
		u := jsonx.NewObject()
		u.Set("goal", "g:"+jsonx.MarshalString(cur.Val("goal")))
		u.Set("activePath", []any{"a", "gone"})
		return u, nil
	}
	run := func(gen any, fn func(*jsonx.Object) (*jsonx.Object, error)) (string, error) {
		db := setup(t, sp(`{"goal":1,"activePath":["a"],"z":true}`), "a")
		if _, err := db.Exec(`ALTER TABLE chat_threads ADD COLUMN is_generating INTEGER DEFAULT 0`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE chat_threads SET is_generating = ?`, gen); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		err = UpdateMetadata(ctx, tx, "t", true, fn)
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback() //nolint:errcheck
		}
		meta, _ := threadState(t, db)
		return meta, err
	}
	meta, err := run(0, goal)
	if err != nil || meta != `{"goal":"g:1","activePath":["a"],"z":true}` {
		t.Errorf("idle: %v %s", err, meta)
	}
	if meta, err := run(1, goal); !errors.Is(err, ErrDefer) || meta != `{"goal":1,"activePath":["a"],"z":true}` {
		t.Errorf("generating: %v %s", err, meta)
	}
	if meta, err := run(nil, func(*jsonx.Object) (*jsonx.Object, error) { return nil, ErrDefer }); !errors.Is(err, ErrDefer) || meta != `{"goal":1,"activePath":["a"],"z":true}` {
		t.Errorf("fn deferred: %v %s", err, meta)
	}
}
