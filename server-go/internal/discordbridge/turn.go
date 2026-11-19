package discordbridge

import (
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// gen is ActiveGeneration.
type gen struct {
	seq             int64
	channelID       string
	threadID        string
	userID          string
	userMessageID   string
	userMessageText string
	accumulatedText string
	// countedText is, per assistant message, the text already in
	// accumulatedText (a full frame adds only what its deltas did not).
	countedText          map[string]string
	toolStatus           int
	completed            bool
	responseSent         bool
	hadToolCalls         bool
	isCommitmentFollowup bool
	isGroupChat          bool
	isVoiceMessage       bool
	overlapped           bool
	earlySentText        string
	lastActivity         int64
	stopTyping           func()
	stopWatchdog         func() // the generationTimer (nil: none)
}

func (g *gen) stopTimers() {
	if g.stopTyping != nil {
		g.stopTyping()
	}
	if g.stopWatchdog != nil {
		g.stopWatchdog()
	}
}

type inboundMessage struct {
	channelID     string
	userID        string
	text          string
	username      string
	userMessageID string
	imagePaths    any
	audioPaths    any
	filePaths     any
	isGuild       bool
	avatarURL     string
}

// dropGen is activeGenerations.delete(threadId) — of this generation.
func (b *Bot) dropGen(threadID string, g *gen) {
	b.mu.Lock()
	if b.gens[threadID] == g {
		delete(b.gens, threadID)
	}
	b.mu.Unlock()
}

// cleanupGeneration is DiscordBridge.cleanupGeneration.
func (b *Bot) cleanupGeneration(threadID string) {
	b.mu.Lock()
	g := b.gens[threadID]
	delete(b.gens, threadID)
	b.mu.Unlock()
	if g != nil {
		g.stopTimers()
	}
}

// cleanupAllGenerations is DiscordBridge.cleanupAllGenerations: dropped
// without a word to the channel.
func (b *Bot) cleanupAllGenerations() {
	b.mu.Lock()
	var gens []*gen
	for k, g := range b.gens {
		gens = append(gens, g)
		delete(b.gens, k)
	}
	b.mu.Unlock()
	for _, g := range gens {
		g.stopTimers()
	}
}

// handleMessage is DiscordBridge.handleMessage.
func (b *Bot) handleMessage(m inboundMessage) {
	// The chat log line and the owner's selfie shortcut stay in Node.
	v, err := b.call("inbound", obj("channelId", m.channelID, "userId", m.userID, "text", m.text, "username", optStr(m.username), "userMessageId", optStr(m.userMessageID), "isGuild", m.isGuild))
	if err != nil {
		b.logf("inbound: %v", err)
		return
	}
	if get(v, "handled") == true {
		return
	}
	if err := b.turn(m); err != nil {
		b.logf("handleMessage error: %v", err)
		_, _ = b.sendDedup(m.channelID, "❌ Error, please retry.", "")
	}
}

func (b *Bot) turn(m inboundMessage) error {
	isGroupChat := m.isGuild
	text := m.text
	settings := b.settings()
	discordDefaultModel := get(settings, "discord", "defaultModel")
	defaultModel := or(discordDefaultModel, get(settings, "chat", "defaultModel"))

	// 'group' for guild channels (a shared thread per channel), the user for DMs.
	mappingUserID := m.userID
	if isGroupChat {
		mappingUserID = "group"
	}
	ws, err := b.call("workspace", obj("channelId", m.channelID))
	if err != nil {
		return err
	}
	channelWorkspaceID := get(ws, "workspaceId")
	threadID, isNew, err := b.getOrCreateMapping(m.channelID, mappingUserID, defaultModel, channelWorkspaceID)
	if err != nil {
		return err
	}
	if isNew && m.username != "" {
		if _, err := b.call("update-thread", obj("threadId", threadID, "title", "Discord: "+m.username)); err != nil {
			return err
		}
	}
	// Lazy update: the channel's workspace binding changed.
	if wsID := str(channelWorkspaceID); !isNew && wsID != "" {
		t, err := b.thread(threadID)
		if err != nil {
			return err
		}
		if t != nil && t.workspaceID.String != wsID {
			if _, err := b.call("update-thread", obj("threadId", threadID, "workspaceId", wsID)); err != nil {
				return err
			}
		}
	}

	overlapped := false
	b.mu.Lock()
	busyGen := b.gens[threadID]
	b.mu.Unlock()
	if busyGen != nil {
		busyThreadID := threadID
		title := "Discord Chat"
		if m.username != "" {
			title = "Discord: " + m.username
		}
		newID, err := b.createThread(title, defaultModel, channelWorkspaceID, busyThreadID)
		if err != nil {
			return err
		}
		if err := b.setActiveThread(m.channelID, mappingUserID, newID); err != nil {
			return err
		}
		// Both answers are now in flight and can land in either order.
		b.mu.Lock()
		if g := b.gens[busyThreadID]; g != nil {
			g.overlapped = true
		}
		b.mu.Unlock()
		overlapped = true
		threadID = newID
		text = "[System: Previous thread (" + busyThreadID + ") is still processing.]\n\n" + text
	}

	stopTyping := b.startTypingLoop(m.channelID)
	g := &gen{
		channelID:       m.channelID,
		threadID:        threadID,
		userID:          m.userID,
		userMessageID:   m.userMessageID,
		userMessageText: text,
		stopTyping:      stopTyping,
		isGroupChat:     isGroupChat,
		isVoiceMessage:  strings.Contains(text, "[Voice message transcription]"),
		overlapped:      overlapped,
	}
	b.mu.Lock()
	// Clear the dedup guard so generation_completed is not skipped.
	delete(b.recentlySent, threadID)
	b.setGen(threadID, g)
	b.mu.Unlock()
	b.startWatchdog(g)

	// The channel's default model wins over the thread's, so a change in the
	// Discord settings takes effect at once.
	t, err := b.thread(threadID)
	if err != nil {
		return err
	}
	var threadModel any
	if t != nil && t.model.Valid {
		threadModel = t.model.String
	}
	model := or(discordDefaultModel, threadModel, defaultModel)
	if !jsonx.Truthy(model) {
		stopTyping()
		_, _ = b.sendDedup(m.channelID, "❌ No model configured. Please set a default model in Alma settings.", "")
		b.dropGen(threadID, g)
		return nil
	}

	if !b.wsIsOpen() {
		stopTyping()
		_, _ = b.sendDedup(m.channelID, "❌ Internal connection error, please retry.", "")
		b.dropGen(threadID, g)
		return nil
	}
	in, err := b.call("turn-input", obj(
		"channelId", m.channelID, "userId", m.userID, "text", text, "username", optStr(m.username),
		"imagePaths", m.imagePaths, "audioPaths", m.audioPaths, "filePaths", m.filePaths,
		"isGuild", isGroupChat, "avatarUrl", optStr(m.avatarURL),
	))
	if err != nil {
		return err
	}
	data := obj("threadId", threadID, "model", model, "userMessage", obj("role", "user", "parts", get(in, "parts")))
	if ec := str(get(in, "ephemeralContext")); ec != "" {
		data.Set("ephemeralContext", ec)
	}
	data.Set("source", "discord")
	if err := b.wsSend("generate_response", data); err != nil {
		b.logf("WS send error: %v", err)
		stopTyping()
		_, _ = b.sendDedup(m.channelID, "❌ Failed to send message, please retry.", "")
		b.dropGen(threadID, g)
	}
	return nil
}

// startWatchdog is the generation idle timeout: every 30 s; 5 minutes idle
// (15 with tools in use) ends the turn with whatever the thread has.
func (b *Bot) startWatchdog(g *gen) {
	stop := make(chan struct{})
	var once sync.Once
	b.mu.Lock()
	g.stopWatchdog = func() { once.Do(func() { close(stop) }) }
	started := nowMS()
	b.mu.Unlock()
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-b.ctx.Done():
				return
			case <-t.C:
			}
			b.mu.Lock()
			cur := b.gens[g.threadID]
			if cur == nil || cur.completed {
				b.mu.Unlock()
				return
			}
			last := cur.lastActivity
			if last == 0 {
				last = started
			}
			limit := int64(5 * 60 * 1000)
			if cur.toolStatus > 0 {
				limit = 15 * 60 * 1000
			}
			if nowMS()-last < limit {
				b.mu.Unlock()
				continue
			}
			cur.completed = true
			delete(b.gens, g.threadID)
			b.mu.Unlock()
			if cur.stopTyping != nil {
				cur.stopTyping()
			}
			if _, msg, err := b.lastAssistant(g.threadID); err == nil && msg != nil {
				if recovered := textOf(msg); recovered != "" {
					_, _ = b.sendDedup(g.channelID, recovered, "")
				}
			}
			return
		}
	}()
}

// --- commands ---

const help = "👋 **Alma** here!\n\n" +
	"Send me any message and I'll respond using AI.\n\n" +
	"**Commands:**\n" +
	"`/new [title]` - Start a new conversation\n" +
	"`/stop` - Stop current generation\n" +
	"`/model` - Show/switch current model"

// handleCommand is DiscordBridge.handleCommand.
func (b *Bot) handleCommand(channelID, userID, command, args string) {
	if err := b.command(channelID, userID, command, args); err != nil {
		b.logf("handleCommand error: %v", err)
		_, _ = b.sendDedup(channelID, "❌ Command failed", "")
	}
}

func (b *Bot) command(channelID, userID, command, args string) error {
	switch command {
	case "start", "help":
		_, err := b.sendDedup(channelID, help, "")
		return err
	case "new":
		title := args
		if title == "" {
			title = "New Chat"
		}
		s := b.settings()
		defaultModel := or(get(s, "discord", "defaultModel"), get(s, "chat", "defaultModel"))
		// The current thread is the new one's parent.
		parent, ok, err := b.activeMapping(channelID, userID)
		if err != nil {
			return err
		}
		ws, err := b.call("workspace", obj("channelId", channelID))
		if err != nil {
			return err
		}
		var parentID any
		if ok && parent != "" {
			parentID = parent
		}
		id, err := b.createThread(title, defaultModel, get(ws, "workspaceId"), parentID)
		if err != nil {
			return err
		}
		if err := b.setActiveThread(channelID, userID, id); err != nil {
			return err
		}
		parentHint := ""
		if parentID != nil {
			parentHint = " (inherited from " + jsSlice8(parent) + "…)"
		}
		_, err = b.sendDedup(channelID, "✅ New conversation created: \""+title+"\""+parentHint+"\n🆔 Thread: `"+id+"`", "")
		return err
	case "stop":
		b.mu.Lock()
		var hit *gen
		for _, g := range b.gens {
			if g.channelID == channelID && (hit == nil || g.seq < hit.seq) {
				hit = g
			}
		}
		b.mu.Unlock()
		if hit != nil {
			if b.wsIsOpen() {
				_ = b.wsSend("stop_generation", obj("threadId", hit.threadID))
			}
			_, err := b.sendDedup(channelID, "🛑 Generation stopped.", "")
			b.cleanupGeneration(hit.threadID)
			return err
		}
		_, err := b.sendDedup(channelID, "No active generation to stop.", "")
		return err
	case "model":
		s := b.settings()
		current := or(get(s, "discord", "defaultModel"), get(s, "chat", "defaultModel"), "Not set")
		_, err := b.call("model-menu", obj("channelId", channelID, "currentModel", jsonx.ToString(current)))
		return err
	default:
		// Unknown commands go in as a message (a DM-style mapping: Node passes no isGuild).
		b.handleMessage(inboundMessage{channelID: channelID, userID: userID, text: jsonx.TrimJS("/" + command + " " + args)})
		return nil
	}
}

// jsSlice8 is s.slice(0, 8) (thread ids are ASCII).
func jsSlice8(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
