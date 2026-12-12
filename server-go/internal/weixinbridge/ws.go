package weixinbridge

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Bot is one WeixinBridge whose brain runs here.
type Bot struct {
	s      *Service
	id     string
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	gens   map[string]*gen // pendingGenerations: threadId → generation
	genSeq int64           // the Map's insertion order
	// steered is steeredThreads: a thread with an in-flight steer, whose
	// completion is ours even with no pending generation.
	steered map[string]steer
	// lastDelivered is lastDeliveredAssistantMsgId, per thread.
	lastDelivered map[string]string
	// modelChoices is the numbered list of the last /model, per conversation.
	modelChoices map[string][]string
	// forwarded is the assistant messages already sent to WeChat
	// (background.go), so a message goes out once.
	forwarded map[string]bool
	// stoppedAt is when /stop ended the thread's turn (ms).
	stoppedAt map[string]int64

	wsMu   sync.Mutex
	wsOpen bool
	wsOut  chan []byte
}

type steer struct {
	conversationID string
	at             int64
	isVoiceInput   bool
}

func newBot(s *Service, id string) *Bot {
	ctx, cancel := context.WithCancel(context.Background())
	return &Bot{
		s: s, id: id, ctx: ctx, cancel: cancel,
		gens:          map[string]*gen{},
		steered:       map[string]steer{},
		lastDelivered: map[string]string{},
		modelChoices:  map[string][]string{},
		forwarded:     map[string]bool{},
		stoppedAt:     map[string]int64{},
		wsOut:         make(chan []byte, 256),
	}
}

func (b *Bot) logf(format string, args ...any) { b.s.cfg.Logf("[WeixinBrain] "+format, args...) }

// start is WeixinBridge.connectWebSocket (Node starts the bot).
func (b *Bot) start() { go b.wsLoop() }

// stop is WeixinBridge.stop: the watchdogs end and the socket closes. Node
// rejects the messages still waiting (WeixinBot reports 'Bridge stopped').
func (b *Bot) stop() {
	b.mu.Lock()
	gens := b.gens
	b.gens = map[string]*gen{}
	b.steered = map[string]steer{}
	b.mu.Unlock()
	for _, g := range gens {
		g.stopTimers()
	}
	b.cancel()
}

// setGen is pendingGenerations.set(threadId, g).
func (b *Bot) setGen(threadID string, g *gen) {
	if old := b.gens[threadID]; old != nil {
		g.seq = old.seq // Map.set keeps an existing key's place
	} else {
		b.genSeq++
		g.seq = b.genSeq
	}
	b.gens[threadID] = g
}

// --- /ws/threads ---

var errWSClosed = errors.New("WebSocket is not open")

func (b *Bot) wsIsOpen() bool {
	b.wsMu.Lock()
	defer b.wsMu.Unlock()
	return b.wsOpen
}

// wsSend is ws.send(JSON.stringify({type, data})) on an open socket.
func (b *Bot) wsSend(typ string, data *jsonx.Object) error {
	m := obj("type", typ, "data", data)
	raw := jsonx.Marshal(m)
	b.wsMu.Lock()
	defer b.wsMu.Unlock()
	if !b.wsOpen {
		return errWSClosed
	}
	select {
	case b.wsOut <- raw:
		return nil
	default:
		return errors.New("WebSocket send queue full")
	}
}

// wsLoop is connectWebSocket + scheduleReconnect: the socket comes back
// after 1 s, doubling to at most 30 s, while the brain runs; a connection
// that opens resets the delay. A close keeps the pending generations (Node
// keeps them too: their watchdogs detach or expire them).
func (b *Bot) wsLoop() {
	attempts := 0
	for {
		if b.wsConnectOnce() {
			attempts = 0
		}
		if b.ctx.Err() != nil {
			return
		}
		delay := time.Second << min(attempts, 5)
		if delay > 30*time.Second {
			delay = 30 * time.Second
		}
		attempts++
		select {
		case <-b.ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

// wsConnectOnce runs one connection; whether it opened.
func (b *Bot) wsConnectOnce() bool {
	url := ""
	if b.s.cfg.WSURL != nil {
		url = b.s.cfg.WSURL()
	}
	if url == "" {
		return false
	}
	dctx, dcancel := context.WithTimeout(b.ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dctx, url, nil)
	dcancel()
	if err != nil {
		b.logf("WebSocket error: %v", err)
		return false
	}
	conn.SetReadLimit(64 << 20)
	defer conn.CloseNow()
	b.wsMu.Lock()
	if b.ctx.Err() != nil {
		b.wsMu.Unlock()
		return false
	}
	b.wsOpen = true
	for len(b.wsOut) > 0 {
		<-b.wsOut
	}
	b.wsMu.Unlock()
	b.logf("WebSocket connected")

	// The writer stops with the reader (gone): it waits for a frame to
	// send, and none comes once wsOpen is false, so waiting on it kept
	// a dropped socket from ever being redialled (Discord: 慕慕珍珍).
	gone := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-b.ctx.Done():
				return
			case <-gone:
				return
			case raw := <-b.wsOut:
				wctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
				err := conn.Write(wctx, websocket.MessageText, raw)
				cancel()
				if err != nil {
					conn.CloseNow()
					return
				}
			}
		}
	}()
	for {
		_, data, err := conn.Read(b.ctx)
		if err != nil {
			break
		}
		v, err := jsonx.Parse(data)
		if err != nil {
			b.logf("WS parse error: %v", err)
			continue
		}
		b.handleWsMessage(v)
	}
	b.wsMu.Lock()
	b.wsOpen = false
	b.wsMu.Unlock()
	close(gone)
	conn.CloseNow()
	<-done
	b.logf("WebSocket disconnected")
	return true
}
