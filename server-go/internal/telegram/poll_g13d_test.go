package telegram

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// G13d: with a key, Go keeps the offset and the seen set. A redelivered
// update is dropped without Node, a batch Go claims whole never reaches
// Node, a failed post to Node loses nothing, the same key goes on from its
// offset after a restart, and a defer hands Node the offset and seen set.
func TestPollGoOffsetSeen(t *testing.T) {
	batches := []string{
		`[{"update_id":7,"message":{"text":"a"}},{"update_id":8,"callback_query":{"id":"c"}}]`,
		`[{"update_id":7,"message":{"text":"a"}},{"update_id":8,"callback_query":{"id":"c"}}]`, // redelivered
		`[{"update_id":9,"callback_query":{"id":"d"}}]`,                                        // Go's only
		`[{"update_id":10,"message":{"text":"b"}},{"update_id":10,"message":{"text":"b"}}]`,   // Node fails, then again
		`[{"update_id":10,"message":{"text":"b"}}]`,
	}
	var mu sync.Mutex
	n := 0
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		if k <= len(batches) {
			return jsonRes(200, `{"ok":true,"result":`+batches[k-1]+`}`), nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	fails := 1
	rec := &rtRecorder{fn: func(b *jsonx.Object) (*jsonx.Object, error) {
		if strings.Contains(string(jsonx.Marshal(b)), `"text":"b"`) && fails > 0 {
			fails--
			return nil, errors.New("down")
		}
		o := jsonx.NewObject()
		o.Set("ok", true)
		o.Set("offset", float64(1)) // ignored: the offset is Go's
		return o, nil
	}}
	var handled []string
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Gone: errGone, Sleep: noSleep,
		Claim: func(_ string, u any) bool { return u.(*jsonx.Object).Val("callback_query") != nil },
		Handle: func(_ string, u any) {
			mu.Lock()
			handled = append(handled, string(jsonx.Marshal(u)))
			mu.Unlock()
		},
	})
	defer rt.Close()
	if err := rt.StartKeyed("p1", "1:x", "brain", float64(3), "k1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "6 polls", func() bool { return len(ff.all()) >= 6 })
	offs := []string{}
	for _, c := range ff.all()[:6] {
		s := string(c.body)
		offs = append(offs, s[len(`{"offset":`):strings.Index(s, ",")])
	}
	if got := strings.Join(offs, " "); got != "3 9 9 10 10 11" {
		t.Fatalf("offsets %s", got)
	}
	got := rec.all()
	var bodies []string
	for _, b := range got {
		bodies = append(bodies, string(jsonx.Marshal(b)))
	}
	want := []string{
		`{"op":"updates","id":"p1","updates":[{"update_id":7,"message":{"text":"a"}}]}`,
		`{"op":"updates","id":"p1","updates":[{"update_id":10,"message":{"text":"b"}}]}`,
		`{"op":"updates","id":"p1","updates":[{"update_id":10,"message":{"text":"b"}}]}`,
	}
	if strings.Join(bodies, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rt:\n%s", strings.Join(bodies, "\n"))
	}
	mu.Lock()
	h := strings.Join(handled, " ")
	mu.Unlock()
	if h != `{"update_id":8,"callback_query":{"id":"c"}} {"update_id":9,"callback_query":{"id":"d"}}` {
		t.Fatalf("handled %s", h)
	}
	rt.Stop("p1")

	// The same bot again: from its offset, not Node's.
	mu.Lock()
	n = 100
	mu.Unlock()
	rt.StartKeyed("p2", "1:x", "brain", float64(0), "k1")
	waitFor(t, "a poll", func() bool { return len(ff.all()) >= 7 })
	if b := string(ff.all()[6].body); !strings.HasPrefix(b, `{"offset":11,`) {
		t.Fatalf("restart %s", b)
	}
	rt.Stop("p2")

	// Node's own offset for a key Go has not seen, and none without a key.
	for _, key := range []string{"k2", ""} {
		before := len(ff.all())
		rt.StartKeyed("p3", "1:x", "brain", float64(4), key)
		waitFor(t, "a poll", func() bool { return len(ff.all()) > before })
		if b := string(ff.all()[before].body); !strings.HasPrefix(b, `{"offset":4,`) {
			t.Fatalf("key %q: %s", key, b)
		}
		rt.Stop("p3")
	}
}

func TestPollGoOffsetDefer(t *testing.T) {
	n := 0
	var mu sync.Mutex
	ff := &fakeFetch{fn: func(ctx context.Context, c call) (*providers.FetchResult, error) {
		mu.Lock()
		n++
		k := n
		mu.Unlock()
		if k == 1 {
			return jsonRes(200, `{"ok":true,"result":[{"update_id":20,"callback_query":{"id":"c"}},{"update_id":21,"message":{}}]}`), nil
		}
		return nil, providers.ErrUnportedFetch
	}}
	rec := &rtRecorder{fn: func(*jsonx.Object) (*jsonx.Object, error) { return jsonx.NewObject(), nil }}
	rt := New(Config{Fetch: ff.fetch, RT: rec.rt, Sleep: noSleep,
		Claim:  func(_ string, u any) bool { return u.(*jsonx.Object).Val("callback_query") != nil },
		Handle: func(string, any) {},
	})
	defer rt.Close()
	rt.StartKeyed("p", "1:x", "brain", float64(0), "k")
	waitFor(t, "defer", func() bool { return len(rec.all()) >= 2 })
	if b := string(jsonx.Marshal(rec.all()[1])); b != `{"op":"defer","id":"p","offset":22,"seen":["20","21"]}` {
		t.Fatalf("defer %s", b)
	}
}

func TestPollGoOffsetKillSwitch(t *testing.T) {
	for _, env := range []string{EnvNodeOffset, "ALMA_NODE_CHANNEL_TELEGRAM", "ALMA_NODE_GEN_OWNER"} {
		t.Setenv(env, "1")
		if goOwnsOffset() {
			t.Fatalf("%s: Go owns the offset", env)
		}
		t.Setenv(env, "")
	}
	if !goOwnsOffset() {
		t.Fatal("Go does not own the offset")
	}
}

func TestSeenSetTrim(t *testing.T) {
	s := newSeenSet()
	for i := 0; i < 1001; i++ {
		s.checkAndMark(jsonx.ToString(float64(i)))
	}
	if len(s.order) != 500 || s.order[0] != "501" || s.checkAndMark("500") || !s.checkAndMark("1000") {
		t.Fatalf("%d %s", len(s.order), s.order[0])
	}
}
