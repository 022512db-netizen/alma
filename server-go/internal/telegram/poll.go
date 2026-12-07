package telegram

import (
	"context"
	"errors"
	"math"
	"os"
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
	brain  string     // the Go brain this bot hands its messages to ("" none)
	state  *pollState // Go's offset and seen set (G13d); nil: Node's
	owned  bool       // a bot Go owns outright (G39): no Node poll behind it
	cancel context.CancelFunc
	done   chan struct{}
}

// EnvNodeOffset keeps the offset and the seen set in Node's TelegramBot
// (as ALMA_NODE_CHANNEL_TELEGRAM, _GEN_OWNER and _GEN_REGISTRY do).
const EnvNodeOffset = "ALMA_NODE_TG_OFFSET"

// goOwnsOffset is whether Go keeps a bot's offset and seen set.
func goOwnsOffset() bool {
	for _, k := range []string{EnvNodeOffset, "ALMA_NODE_CHANNEL_TELEGRAM", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		if os.Getenv(k) == "1" {
			return false
		}
	}
	return true
}

// pollState is one TelegramBot's this.offset and this.seenUpdates, kept
// by its key across its polls (a stop and start of the same bot goes on
// from where it was, as Node's fields did).
type pollState struct {
	offset any
	seen   *seenSet
}

// seenSet is BoundedSeenSet (inbound-dedupe.ts): the last limit ids, cut
// to the newest half when it grows past limit.
type seenSet struct {
	limit int
	order []string
	has   map[string]bool
}

func newSeenSet() *seenSet { return &seenSet{limit: 1000, has: map[string]bool{}} }

// checkAndMark is true when id was seen; it marks id otherwise.
func (s *seenSet) checkAndMark(id string) bool {
	if s.has[id] {
		return true
	}
	s.has[id] = true
	s.order = append(s.order, id)
	if len(s.order) > s.limit {
		keep := append([]string(nil), s.order[len(s.order)-s.limit/2:]...)
		s.order = keep
		s.has = make(map[string]bool, len(keep))
		for _, k := range keep {
			s.has[k] = true
		}
	}
	return false
}

func (s *seenSet) ids() []any {
	out := make([]any, len(s.order))
	for i, k := range s.order {
		out[i] = k
	}
	return out
}

// updateKey is String(update.update_id).
func updateKey(u any) string {
	v := authbase.Opt(u, "update_id")
	if authbase.IsUndef(v) {
		return "undefined"
	}
	return jsonx.ToString(v)
}

// nextOffset is update.update_id + 1 for a number (NaN, sent as null,
// otherwise).
func nextOffset(u any) any {
	if f, ok := authbase.Opt(u, "update_id").(float64); ok {
		return f + 1
	}
	return nil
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
// running for id is stopped first. brain is the Go brain (telegrambridge)
// the bot hands its messages to, "" when Node owns the brain; Config.Claim
// is asked about each update of such a bot.
func (rt *Runtime) Start(id, token, brain string, offset any) error {
	return rt.StartKeyed(id, token, brain, offset, "")
}

// StartKeyed is Start for the TelegramBot whose key is key: unless Node
// keeps them (goOwnsOffset), Go keeps that bot's offset and seen set from
// here (offset is used for a key Go has not seen). key "": Node keeps them.
func (rt *Runtime) StartKeyed(id, token, brain string, offset any, key string) error {
	return rt.start(id, token, brain, offset, key, false)
}

// StartOwned polls the bot Go owns outright (telegrambridge's own bot,
// G39): Go keeps its offset and seen set, every update goes to
// Config.Claim / Handle, and a transport Go cannot make is retried with a
// back-off instead of handed to a Node poll that does not exist. The
// offset starts at 0 as TelegramBot's did, and is kept per token.
func (rt *Runtime) StartOwned(id, token string) error {
	return rt.start(id, token, id, float64(0), id+"\x00"+token, true)
}

func (rt *Runtime) start(id, token, brain string, offset any, key string, owned bool) error {
	if token == "" {
		return errors.New("token required")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &poll{id: id, token: token, brain: brain, owned: owned, cancel: cancel, done: make(chan struct{})}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		cancel()
		return errors.New("telegram runtime closed")
	}
	if key != "" && (owned || goOwnsOffset()) {
		st := rt.states[key]
		if st == nil {
			st = &pollState{offset: offset, seen: newSeenSet()}
			rt.states[key] = st
		}
		p.state = st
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
	if p.state != nil {
		offset = p.state.offset
	}
	errs := 0
	u := authbase.URL(APIBase + "bot" + p.token + "/getUpdates")
	fetch := rt.cfg.Fetch
	if p.owned {
		fetch = rt.cfg.OwnedFetch
	}
	for ctx.Err() == nil {
		res, err := fetch(ctx, "net", "POST", u, []providers.Header{{Name: "Content-Type", Value: "application/json"}}, getUpdatesBody(jsonUndefinedToNull(offset)))
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, providers.ErrUnportedFetch) && !p.owned {
			// Node runs this bot's pollLoop itself from here on (from Go's
			// offset and seen set, when they were Go's).
			b := jsonx.NewObject()
			b.Set("op", "defer")
			b.Set("id", p.id)
			if p.state != nil {
				rt.mu.Lock()
				b.Set("offset", jsonUndefinedToNull(p.state.offset))
				b.Set("seen", p.state.seen.ids())
				rt.mu.Unlock()
			}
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
		if p.state != nil {
			if !rt.ingest(ctx, p, updates) {
				return
			}
			offset = p.state.offset
			continue
		}
		b := jsonx.NewObject()
		b.Set("op", "updates")
		b.Set("id", p.id)
		b.Set("updates", updates)
		claimed := rt.claims(p, updates)
		if len(claimed) > 0 {
			ids := make([]any, 0, len(claimed))
			for _, u := range updates {
				if id, _ := authbase.Opt(u, "update_id").(float64); claimed[id] != nil {
					ids = append(ids, id)
				}
			}
			b.Set("claim", ids)
		}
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
		rt.handleClaimed(p, updates, claimed, ans.Val("go"))
	}
}

// ingest is TelegramBot.ingestGoUpdates for a bot whose offset and seen
// set are Go's: each update advances the offset and is dropped when seen;
// the fresh ones Go preprocesses (Config.Claim) run here, the others go to
// Node's handleUpdate in one {op:'updates'} (none: Node is not called),
// Node's first, in the batch's order, as before. A failed post to Node
// changes nothing, and the batch comes again from the same offset. false:
// stop polling.
func (rt *Runtime) ingest(ctx context.Context, p *poll, updates []any) bool {
	st := p.state
	rt.mu.Lock()
	inBatch := map[string]bool{}
	var fresh, forNode []any
	claimed := map[int]bool{}
	for _, u := range updates {
		k := updateKey(u)
		if st.seen.has[k] || inBatch[k] {
			continue
		}
		inBatch[k] = true
		fresh = append(fresh, u)
	}
	rt.mu.Unlock()
	for i, u := range fresh {
		if p.brain != "" && rt.cfg.Claim != nil && rt.cfg.Claim(p.brain, u) {
			claimed[i] = true
		} else {
			forNode = append(forNode, u)
		}
	}
	if len(forNode) > 0 {
		b := jsonx.NewObject()
		b.Set("op", "updates")
		b.Set("id", p.id)
		b.Set("updates", forNode)
		if _, err := rt.cfg.RT(ctx, b); err != nil {
			if ctx.Err() != nil || (rt.cfg.Gone != nil && errors.Is(err, rt.cfg.Gone)) {
				return false
			}
			rt.cfg.Logf("[TelegramBot] delivering updates to Node failed: %v", err)
			rt.cfg.Sleep(ctx, redeliverDelay)
			return ctx.Err() == nil
		}
	} else if len(claimed) > 0 {
		rt.cfg.Logf("[TelegramBot] batch of %d taken in Go, offset %v", len(claimed), jsonx.ToString(nextOffset(updates[len(updates)-1])))
	}
	rt.mu.Lock()
	for _, u := range updates {
		st.offset = nextOffset(u)
		st.seen.checkAndMark(updateKey(u))
	}
	rt.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	if rt.cfg.Handle != nil {
		for i, u := range fresh {
			if claimed[i] {
				rt.cfg.Handle(p.brain, u)
			}
		}
	}
	return true
}

// claims are the update_ids of the batch that Go preprocesses itself
// (Config.Claim): Node's TelegramBot still advances its offset and marks
// them seen (the transport stays there) but does not run handleUpdate.
func (rt *Runtime) claims(p *poll, updates []any) map[float64]any {
	if p.brain == "" || rt.cfg.Claim == nil {
		return nil
	}
	var out map[float64]any
	for _, u := range updates {
		id, ok := authbase.Opt(u, "update_id").(float64)
		if !ok || !rt.cfg.Claim(p.brain, u) {
			continue
		}
		if out == nil {
			out = map[float64]any{}
		}
		out[id] = u
	}
	return out
}

// handleClaimed runs Config.Handle for each claimed update Node had not
// seen yet (its answer's go list), in the batch's order.
func (rt *Runtime) handleClaimed(p *poll, updates []any, claimed map[float64]any, fresh any) {
	if len(claimed) == 0 || rt.cfg.Handle == nil {
		return
	}
	list, _ := fresh.([]any)
	ok := map[float64]bool{}
	for _, v := range list {
		if f, isNum := v.(float64); isNum {
			ok[f] = true
		}
	}
	for _, u := range updates {
		id, _ := authbase.Opt(u, "update_id").(float64)
		if _, mine := claimed[id]; mine && ok[id] {
			rt.cfg.Handle(p.brain, u)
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

// ErrNoPoll: Go has no poll for that brain's bot (Node polls, or it
// stopped), so it has no token to send with.
var ErrNoPoll = errors.New("no Go poll for this bot")

// Send is TelegramBot.apiCall(method, body) for the bot whose brain is
// brain, sent from Go (G13d): POST with the JSON body through
// networkFetch's semantics, the parsed answer. providers.ErrUnportedFetch
// and ErrNoPoll mean Node is to send it.
func (rt *Runtime) Send(ctx context.Context, brain, method string, body []byte) (any, error) {
	return rt.send(ctx, brain, method, "content-type", "application/json", body)
}

// SendForm is Send with a FormData body (sendPhoto's and the other
// uploads'): contentType carries the multipart boundary.
func (rt *Runtime) SendForm(ctx context.Context, brain, method, contentType string, body []byte) (any, error) {
	return rt.send(ctx, brain, method, "Content-Type", contentType, body)
}

func (rt *Runtime) send(ctx context.Context, brain, method, ctName, contentType string, body []byte) (any, error) {
	token := ""
	owned := false
	rt.mu.Lock()
	for _, p := range rt.polls {
		if brain != "" && p.brain == brain {
			token, owned = p.token, p.owned
			break
		}
	}
	rt.mu.Unlock()
	if token == "" {
		return nil, ErrNoPoll
	}
	fetch := rt.cfg.Fetch
	if owned {
		fetch = rt.cfg.OwnedFetch
	}
	return botAPIType(ctx, fetch, token, method, ctName, contentType, body)
}

// Call is apiCall(method, body) with token, for a bot Go owns outright
// before (or without) its poll: getMe at start, getChatMember.
func (rt *Runtime) Call(ctx context.Context, token, method string, body []byte) (any, error) {
	return botAPI(ctx, rt.cfg.OwnedFetch, token, method, body)
}

func botAPI(ctx context.Context, fetch FetchFunc, token, method string, body []byte) (any, error) {
	return botAPIType(ctx, fetch, token, method, "content-type", "application/json", body)
}

func botAPIType(ctx context.Context, fetch FetchFunc, token, method, ctName, contentType string, body []byte) (any, error) {
	res, err := fetch(ctx, "net", "POST", authbase.URL(APIBase+"bot"+token+"/"+method), []providers.Header{{Name: ctName, Value: contentType}}, body)
	if err != nil {
		return nil, err
	}
	v, ok := res.JSON()
	if !ok {
		return nil, errors.New("Unexpected token in JSON")
	}
	return v, nil
}
