package feishubridge

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Bot is one FeishuBridge whose brain runs here.
type Bot struct {
	s        *Service
	id       string
	platform string // 'feishu' (CN) or 'lark' (international)
	ctx      context.Context
	cancel   context.CancelFunc

	mu             sync.Mutex
	gens           map[string]*gen // activeGenerations: threadId → generation
	genSeq         int64           // the Map's insertion order
	recentlySent   map[string]bool // recentlySentThreads (guard when assistantMessageId is empty)
	deliveredMsgs  map[string]bool // threadId\x00messageId keys already delivered
	deliveredOrder []string        // FIFO eviction order for deliveredMsgs

	wsMu   sync.Mutex
	wsOpen bool
	wsOut  chan []byte

	// G20b: the bot's lark-cli profile (its manager's profileArgs(), sent
	// with 'start') and the brand's group ledger (nil: Node's).
	profile      []string
	profileKnown bool
	ledger       *ledger

	// G21a: the bot itself is Go's (owned.go): tr is its FeishuBot
	// transport, and no send or step is handed to a Node FeishuBot.
	owned bool
	tr    *transport
}

func newBot(s *Service, id, platform string) *Bot {
	if platform != "lark" {
		platform = "feishu"
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Bot{
		s: s, id: id, platform: platform, ctx: ctx, cancel: cancel,
		gens:          map[string]*gen{},
		recentlySent:  map[string]bool{},
		deliveredMsgs: map[string]bool{},
		wsOut:         make(chan []byte, 256),
	}
}

func (b *Bot) logf(format string, args ...any) { b.s.cfg.Logf("[FeishuBrain] "+format, args...) }

// start is FeishuBridge.start's connectWebSocket (Node starts the bot).
func (b *Bot) start() { go b.wsLoop() }

// stop is FeishuBridge.stop: the generations are dropped (their typing
// reactions taken back while the bot can still answer) and the socket
// closes.
func (b *Bot) stop() {
	b.mu.Lock()
	gens := b.gens
	b.gens = map[string]*gen{}
	b.mu.Unlock()
	for _, g := range gens {
		g.stopTimers()
		if mid, rid := b.takeTypingReaction(g); rid != "" {
			b.removeReaction(mid, rid)
		}
	}
	b.cancel()
}

// setGen is activeGenerations.set(threadId, g).
func (b *Bot) setGen(threadID string, g *gen) {
	if old := b.gens[threadID]; old != nil {
		g.seq = old.seq // Map.set keeps an existing key's place
	} else {
		b.genSeq++
		g.seq = b.genSeq
	}
	b.gens[threadID] = g
}

const deliveredCap = 512

func deliveredKey(threadID, messageID string) string {
	return threadID + "\x00" + messageID
}

// isDeliveredLocked reports whether messageID was already delivered on threadID.
// Caller must hold b.mu.
func (b *Bot) isDeliveredLocked(threadID, messageID string) bool {
	if messageID == "" {
		return false
	}
	return b.deliveredMsgs[deliveredKey(threadID, messageID)]
}

// markDeliveredLocked records messageID as delivered on threadID (bounded FIFO).
// Caller must hold b.mu.
func (b *Bot) markDeliveredLocked(threadID, messageID string) {
	if messageID == "" {
		return
	}
	k := deliveredKey(threadID, messageID)
	if b.deliveredMsgs == nil {
		b.deliveredMsgs = map[string]bool{}
	}
	if b.deliveredMsgs[k] {
		return
	}
	b.deliveredMsgs[k] = true
	b.deliveredOrder = append(b.deliveredOrder, k)
	if len(b.deliveredOrder) > deliveredCap {
		delete(b.deliveredMsgs, b.deliveredOrder[0])
		b.deliveredOrder = b.deliveredOrder[1:]
	}
}

// laterDelete is setTimeout(() => m.delete(k), d).
func laterDelete[V any](b *Bot, m map[string]V, k string, d time.Duration) {
	time.AfterFunc(d, func() {
		b.mu.Lock()
		delete(m, k)
		b.mu.Unlock()
	})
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

// wsLoop is connectWebSocket + scheduleReconnect: on every close the
// running generations are dropped (silently, their typing reactions taken
// back), and the socket comes back after 1 s, doubling to at most 30 s,
// while the bot runs; a connection that opens resets the delay.
func (b *Bot) wsLoop() {
	attempts := 0
	for {
		if b.wsConnectOnce() {
			attempts = 0
		}
		if b.ctx.Err() != nil {
			return
		}
		b.cleanupAllGenerations()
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
