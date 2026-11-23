// Package discordbridge is the Discord bot's brain in Go: DiscordBridge
// (electron/channels/discord-bridge.ts) for a bot whose DiscordBot runs in
// Node. It owns the channel → thread mapping, starting turns (and the busy
// thread's overlap), the slash commands, the typing loop, the generation
// watchdog, the /ws/threads socket and every text reply (server-go/PLAN.md
// "Channel-bot brains in Go").
//
// Node keeps the DiscordBot (gateway client, filters, the should-respond
// classifier, component interactions) and the pieces that need its process:
// the owner's selfie shortcut, the turn's parts and ephemeral context (the
// group history is the bot's), the model menu, voice and media replies, and
// the send dedup the /api/discord routes share (G20 moved the chat log, the
// workspace and thread writes, the commitment classifier and the empty
// media step here: g20.go). The brain
// calls them through /__alma_go/discord-rt {op:'bridge', id, call, args}
// (node.go).
//
// Ownership is chosen once, at startup: Go sets ALMA_GO_DISCORD_BRAIN=1 on
// the Node child unless ALMA_NODE_DISCORD=1, and only then does Node's
// DiscordBridge hand its messages here (op 'start' registers it).
package discordbridge

import (
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

// Path is where Node's DiscordBridge hands the brain its bot's input
// (X-Alma-Go-Secret):
//
//	{op:'start', id}  → {ok}
//	{op:'stop', id}   → {ok}
//	{op:'message', id, channelId, userId, text, username, messageId, imagePaths, audioPaths, filePaths, isGuild, avatarUrl}
//	{op:'command', id, channelId, userId, command, args}
const Path = "/__alma_go/discord-brain"

// EnvBrain is the child env that hands Node's DiscordBridge to this brain.
const EnvBrain = "ALMA_GO_DISCORD_BRAIN"

// Enabled is the kill switch: ALMA_NODE_DISCORD=1 keeps the whole bot —
// brain, gateway and REST wire — in Node.
func Enabled() bool { return os.Getenv("ALMA_NODE_DISCORD") != "1" }

// Config is what the brain needs of the server.
type Config struct {
	DB       func() *sql.DB
	Settings func(ctx context.Context) (*jsonx.Object, error)
	// RT calls Node's /__alma_go/discord-rt (nodebridge.DiscordBridge).
	RT    func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error)
	WSURL func() string
	Logf  func(format string, args ...any)
	// G20: the default workspace's path (DataDir/workspaces/default) and
	// the tool model's text generation (the commitment classifier).
	DataDir string
	Gen     *toolgen.Service
}

// Service holds the bots Node has handed over, by id.
type Service struct {
	cfg  Config
	mu   sync.Mutex
	bots map[string]*Bot
}

func New(cfg Config) *Service {
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	return &Service{cfg: cfg, bots: map[string]*Bot{}}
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
	op := str(body.Val("op"))
	switch op {
	case "start":
		b := newBot(s, id)
		s.mu.Lock()
		old := s.bots[id]
		s.bots[id] = b
		s.mu.Unlock()
		if old != nil {
			old.stop()
		}
		b.start()
	case "stop":
		s.mu.Lock()
		b := s.bots[id]
		delete(s.bots, id)
		s.mu.Unlock()
		if b != nil {
			b.stop()
		}
	case "message", "command":
		b := s.bot(id)
		if b == nil {
			http.Error(w, `{"error":"no such bot"}`, http.StatusGone)
			return
		}
		// DiscordBridge's handlers are fire-and-forget on the DiscordBot
		// side; answer now and run the handler on its own.
		go func() {
			defer func() {
				if p := recover(); p != nil {
					s.cfg.Logf("[DiscordBrain] %s handler panic: %v", op, p)
				}
			}()
			switch op {
			case "message":
				b.handleMessage(inboundMessage{
					channelID:     str(body.Val("channelId")),
					userID:        str(body.Val("userId")),
					text:          str(body.Val("text")),
					username:      str(body.Val("username")),
					userMessageID: str(body.Val("messageId")),
					imagePaths:    body.Val("imagePaths"),
					audioPaths:    body.Val("audioPaths"),
					filePaths:     body.Val("filePaths"),
					isGuild:       body.Val("isGuild") == true,
					avatarURL:     str(body.Val("avatarUrl")),
				})
			case "command":
				b.handleCommand(str(body.Val("channelId")), str(body.Val("userId")), str(body.Val("command")), str(body.Val("args")))
			}
		}()
	default:
		http.Error(w, "unknown op", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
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
}

// --- small JSON helpers ---

func str(v any) string {
	s, _ := v.(string)
	return s
}

// optStr is a JS optional string argument: undefined (null on the wire) for "".
func optStr(s string) any {
	if s == "" {
		return nil
	}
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

func nowMS() int64 { return time.Now().UnixMilli() }
