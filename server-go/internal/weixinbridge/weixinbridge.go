// Package weixinbridge is the WeChat (微信) bot's brain in Go: WeixinBridge
// (electron/channels/weixin-bridge.ts) for a bot whose WeixinBot runs in
// Node. It owns the conversation → thread mapping and the thread's title,
// starting turns (and steering a busy thread's), the commands, the idle
// watchdog and its detach, the /ws/threads socket, the early send at the
// first tool call, and the reply: its text, the files it names, and whether
// it goes as a voice bubble (server-go/PLAN.md "Channel-bot brains in Go").
//
// Node keeps the WeixinBot — the getupdates poll, the message merging, the
// CDN downloads and uploads, the typing loop, the sends — and what needs its
// process: the downloaded media (the turn's parts), the model picker's
// providers, the settings write of /model, and the voice (reading an audio
// file, or the TTS of a voice message's answer). WeixinBot awaits each
// message's reply, so Node holds a promise per message (reqId) that the
// brain settles through the 'deliver' call; a reply that comes after the
// handler stopped waiting goes through the same call without a reqId
// (WeixinBot.sendReply). The brain calls Node through
// /__alma_go/weixin-rt {op:'bridge', id, call, args} (node.go).
//
// Ownership is chosen once, at startup: Go sets ALMA_GO_WEIXIN_BRAIN=1 on
// the Node child unless ALMA_NODE_WEIXIN=1, and only then does Node's
// WeixinBridge hand its messages here (op 'start' registers it).
package weixinbridge

import (
	"context"
	"database/sql"
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/chanbind"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/weixinbot"
)

// Path is where Node's WeixinBridge hands the brain its bot's input
// (X-Alma-Go-Secret):
//
//	{op:'start', id}  → {ok}
//	{op:'stop', id}   → {ok}
//	{op:'message', id, reqId, conversationId, text, mediaTypes} → {ok}; the
//	reply comes later, as the 'deliver' call with that reqId.
const Path = "/__alma_go/weixin-brain"

// EnvBrain is the child env that hands Node's WeixinBridge to this brain;
// EnvURL is where Node reaches it.
const (
	EnvBrain = "ALMA_GO_WEIXIN_BRAIN"
	EnvURL   = "ALMA_GO_WEIXIN_URL"
)

// Enabled is the kill switch: ALMA_NODE_WEIXIN=1 keeps the whole bot in
// Node.
func Enabled() bool { return os.Getenv("ALMA_NODE_WEIXIN") != "1" }

// Config is what the brain needs of the server.
type Config struct {
	DB       func() *sql.DB
	Settings func(ctx context.Context) (*jsonx.Object, error)
	// RT calls Node's /__alma_go/weixin-rt (nodebridge.WeixinBridge).
	RT    func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error)
	WSURL func() string
	Logf  func(format string, args ...any)

	// BotInGo runs the WeixinBot transport here (G13b, transport.go):
	// DataDir holds its weixin-state, HTTP reaches iLink and the CDN,
	// BaseURL is this server (the voice reply's TTS), LocalHTTP calls it.
	BotInGo   bool
	DataDir   string
	HTTP      *http.Client
	BaseURL   func() string
	LocalHTTP *http.Client
	// G44 (g44.go): PluginsEmpty says Node's plugin provider registry is
	// empty (/model's choices are then the database's); MutateSettings is
	// settings.Service.Mutate (set-model).
	PluginsEmpty   func() bool
	MutateSettings func(ctx context.Context, fn func(*jsonx.Object) error) error
	// Owned (G45, owned.go): the bot's lifecycle is Go's too; Node makes
	// no WeixinBridge.
	Owned bool
	// ResolveGroupBot routes messages to a joined multi-bot persona.
	ResolveGroupBot func(ctx context.Context, platform, chatID, text string) (botID, model, badge string, ok bool)
	// BoundChannel is the chat's partner binding (chanbind): a bound
	// chat's messages go to the bot's DM thread.
	BoundChannel chanbind.Resolver
}

// Service holds the bots Node has handed over, by id.
type Service struct {
	cfg  Config
	mu   sync.Mutex
	bots map[string]*Bot

	// The transport (BotInGo): the bot, whether Node has its bridge, and
	// the messages waiting for their reply.
	transport  *weixinbot.Bot
	nodeBridge bool
	pending    map[string]*pendingReply
	reqSeq     int

	life sync.Mutex // owned: one start / stop at a time (owned.go)
}

func New(cfg Config) *Service {
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	return &Service{cfg: cfg, bots: map[string]*Bot{}, pending: map[string]*pendingReply{}}
}

func (s *Service) bot(id string) *Bot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bots[id]
}

// ServeNode answers Path.
func (s *Service) ServeNode(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(data)
	body, ok := jsonx.AsObject(v)
	if err != nil || !ok {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	id := str(body.Val("id"))
	switch op := str(body.Val("op")); op {
	case "start":
		s.startBot(id)
	case "stop":
		s.stopBot(id)
	case "message":
		b := s.bot(id)
		if b == nil {
			http.Error(w, `{"error":"no such bot"}`, http.StatusGone)
			return
		}
		var mediaTypes []string
		if arr, ok := body.Val("mediaTypes").([]any); ok {
			for _, t := range arr {
				mediaTypes = append(mediaTypes, str(t))
			}
		}
		m := inboundMessage{
			reqID:          str(body.Val("reqId")),
			conversationID: str(body.Val("conversationId")),
			text:           str(body.Val("text")),
			mediaTypes:     mediaTypes,
		}
		// The reply is settled later through 'deliver'; a handler that
		// panics still settles it, or WeixinBot would wait (and type) forever.
		go func() {
			defer func() {
				if p := recover(); p != nil {
					s.cfg.Logf("[WeixinBrain] message handler panic: %v", p)
					b.deliverTo(m.reqID, m.conversationID, reply{text: "⚠️ Error:\n" + jsonx.ToString(p)})
				}
			}()
			b.handleMessage(m)
		}()
	default:
		http.Error(w, "unknown op", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// startBot is the brain's 'start' (ensureGoBrain): the bot under id, and
// (BotInGo) the transport, polling when logged in.
func (s *Service) startBot(id string) {
	// One WeixinBridge runs: a bot registered under another id is one a
	// Node child that went away never stopped. It would keep its socket,
	// and the replies of the turns it started would go to a handler that no
	// longer exists; the new bot takes those turns over.
	b := newBot(s, id)
	s.mu.Lock()
	var olds []*Bot
	for oid, o := range s.bots {
		olds = append(olds, o)
		delete(s.bots, oid)
	}
	s.bots[id] = b
	s.mu.Unlock()
	for _, o := range olds {
		b.adopt(o)
		o.stop()
	}
	b.start()
	if s.cfg.BotInGo {
		// WeixinBridge.start: the bot, and its poll when logged in.
		if t := s.ensureTransport(); t.UserLoggedIn() {
			t.Start()
		}
	}
}

// stopBot is the brain's 'stop': the bot under id, and the transport.
func (s *Service) stopBot(id string) {
	s.mu.Lock()
	b := s.bots[id]
	delete(s.bots, id)
	s.mu.Unlock()
	if b != nil {
		b.stop()
	}
	if s.cfg.BotInGo {
		s.dropTransport()
	}
}

// Close stops every bot (server shutdown).
func (s *Service) Close() {
	s.mu.Lock()
	bots := s.bots
	s.bots = map[string]*Bot{}
	s.mu.Unlock()
	for _, b := range bots {
		b.stop()
	}
	if s.cfg.BotInGo {
		s.dropTransport()
	}
}

// --- small JSON helpers ---

func str(v any) string {
	s, _ := v.(string)
	return s
}

func get(v any, keys ...string) any {
	for _, k := range keys {
		o, ok := jsonx.AsObject(v)
		if !ok {
			return nil
		}
		v = o.Val(k)
	}
	return v
}

func obj(kv ...any) *jsonx.Object {
	o := jsonx.NewObject()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func nowMS() int64 { return time.Now().UnixMilli() }
