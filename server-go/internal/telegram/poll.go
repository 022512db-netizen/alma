package telegram

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/yetone/alma/server-go/internal/authbase"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
)

// redeliverDelay is the wait before polling again from the same offset
// when Node did not take a batch.
const redeliverDelay = 2 * time.Second

// poll is one bot's getUpdates loop (TelegramBot.pollLoop).
type poll struct {
	id     string
	token  string
	cancel context.CancelFunc
	done   chan struct{}
}

func (p *poll) halt() {
	p.cancel()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
	}
}

// Start runs the poll for Node's bot id from offset (Node's this.offset,
// any JSON value: it is sent as JSON.stringify would). A poll already
// running for id is stopped first.
func (rt *Runtime) Start(id, token string, offset any) error {
	if token == "" {
		return errors.New("token required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &poll{id: id, token: token, cancel: cancel, done: make(chan struct{})}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		cancel()
		return errors.New("telegram runtime closed")
	}
	old := rt.polls[id]
	rt.polls[id] = p
	rt.mu.Unlock()
	if old != nil {
		old.halt()
	}
	go func() {
		defer close(p.done)
		rt.loop(ctx, p, offset)
		rt.mu.Lock()
		if rt.polls[id] == p {
			delete(rt.polls, id)
		}
		rt.mu.Unlock()
	}()
	return nil
}

// Stop ends id's poll and aborts its in-flight getUpdates.
func (rt *Runtime) Stop(id string) {
	rt.mu.Lock()
	p := rt.polls[id]
	delete(rt.polls, id)
	rt.mu.Unlock()
	if p != nil {
		p.halt()
	}
}

// Polling reports whether id has a running poll (tests).
func (rt *Runtime) Polling(id string) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.polls[id] != nil
}

// getUpdatesBody is JSON.stringify of pollLoop's request body.
func getUpdatesBody(offset any) []byte {
	return []byte(`{"offset":` + string(jsonx.Marshal(offset)) + `,"timeout":15,"allowed_updates":["message","callback_query","message_reaction"]}`)
}

// backoff is min(5000·2^(n-1), 60000) ms.
func backoff(n int) time.Duration {
	return time.Duration(math.Min(5000*math.Pow(2, float64(n-1)), 60000)) * time.Millisecond
}

func (rt *Runtime) loop(ctx context.Context, p *poll, offset any) {
	errs := 0
	u := authbase.URL(APIBase + "bot" + p.token + "/getUpdates")
	for ctx.Err() == nil {
		res, err := rt.cfg.Fetch(ctx, "net", "POST", u, []providers.Header{{Name: "Content-Type", Value: "application/json"}}, getUpdatesBody(jsonUndefinedToNull(offset)))
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, providers.ErrUnportedFetch) {
			// Node runs this bot's pollLoop itself from here on.
			b := jsonx.NewObject()
			b.Set("op", "defer")
			b.Set("id", p.id)
			if _, err := rt.cfg.RT(context.Background(), b); err != nil {
				rt.cfg.Logf("[TelegramBot] poll defer to Node failed: %v", err)
			}
			return
		}
		var updates []any
		ok := false
		why := ""
		if err != nil {
			why = err.Error()
		} else if v, parsed := res.JSON(); !parsed {
			why = "invalid JSON"
		} else if o, isObj := jsonx.AsObject(v); isObj && authbase.Truthy(o.Val("ok")) {
			if arr, isArr := o.Val("result").([]any); isArr {
				updates, ok = arr, true
			} else {
				why = authbase.String(authbase.Opt(v, "description"))
			}
		} else {
			why = authbase.String(authbase.Opt(v, "description"))
		}
		if !ok {
			errs++
			d := backoff(errs)
			rt.cfg.Logf("[TelegramBot] getUpdates error (attempt %d): %s. Retrying in %dms", errs, why, d.Milliseconds())
			rt.cfg.Sleep(ctx, d)
			continue
		}
		errs = 0
		if len(updates) == 0 {
			continue
		}
		b := jsonx.NewObject()
		b.Set("op", "updates")
		b.Set("id", p.id)
		b.Set("updates", updates)
		ans, err := rt.cfg.RT(ctx, b)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if rt.cfg.Gone != nil && errors.Is(err, rt.cfg.Gone) {
				return
			}
			// Telegram redelivers from the same offset; Node's seenUpdates
			// drops what it took already.
			rt.cfg.Logf("[TelegramBot] delivering updates to Node failed: %v", err)
			rt.cfg.Sleep(ctx, redeliverDelay)
			continue
		}
		if v, has := ans.Get("offset"); has {
			offset = v
		}
	}
}

// jsonUndefinedToNull: an offset Node could not express (NaN) arrives as
// null, which JSON.stringify also wrote.
func jsonUndefinedToNull(v any) any {
	if authbase.IsUndef(v) {
		return nil
	}
	return v
}
