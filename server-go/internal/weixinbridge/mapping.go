package weixinbridge

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/yetone/alma/server-go/internal/chanbind"
	"github.com/yetone/alma/server-go/internal/chanops"
	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// The channel → thread mapping (channelMappingService for the bot's
// platform 'weixin'), on channel_mappings directly. WeChat chats are
// DMs: the conversation id is both the chat and the user.

const platform = "weixin"

var errNoDB = errors.New("database not open")

func (b *Bot) db() (*sql.DB, error) {
	if b.s.cfg.DB == nil {
		return nil, errNoDB
	}
	db := b.s.cfg.DB()
	if db == nil {
		return nil, errNoDB
	}
	return db, nil
}

func isoNow() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func randomUUID() string {
	var u [16]byte
	_, _ = rand.Read(u[:])
	u[6] = u[6]&0x0f | 0x40
	u[8] = u[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// activeMapping is getActiveChannelMapping.
func (b *Bot) activeMapping(chatID, userID string) (string, bool, error) {
	db, err := b.db()
	if err != nil {
		return "", false, err
	}
	var threadID string
	err = db.QueryRow(`SELECT thread_id FROM channel_mappings WHERE platform = ? AND external_chat_id = ? AND external_user_id = ? AND is_active = 1`, platform, chatID, userID).Scan(&threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return threadID, err == nil, err
}

// binding is the chat's partner binding (chanbind), if it has one.
func (b *Bot) binding(chatID string) (chanbind.Binding, bool) {
	if b.s.cfg.BoundChannel == nil || chatID == "" {
		return chanbind.Binding{}, false
	}
	return b.s.cfg.BoundChannel(b.ctx, platform, chatID)
}

// getOrCreateMapping is channelMappingService.getOrCreateMapping.
func (b *Bot) getOrCreateMapping(chatID, userID string, defaultModel, workspaceID any) (string, bool, error) {
	// A chat that belongs to a bot continues the bot's DM thread.
	if bd, ok := b.binding(chatID); ok {
		db, err := b.db()
		if err != nil {
			return "", false, err
		}
		id, err := chanbind.Route(b.ctx, db, platform, chatID, userID, bd)
		return id, false, err
	}
	if id, ok, err := b.activeMapping(chatID, userID); err != nil || ok {
		return id, false, err
	}
	// channelMappingService titles every new mapping's thread "Telegram Chat";
	// the bridge renames it after the first message (weixinThreadTitle).
	threadID, err := b.createThread("Telegram Chat", defaultModel, workspaceID, nil)
	if err != nil {
		return "", false, err
	}
	db, err := b.db()
	if err != nil {
		return "", false, err
	}
	now := isoNow()
	_, err = db.Exec(`INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		randomUUID(), platform, chatID, userID, threadID, now, now)
	if err != nil {
		return "", false, err
	}
	return threadID, true, nil
}

// setActiveThread is setActiveChannelMapping.
func (b *Bot) setActiveThread(chatID, userID, threadID string) error {
	db, err := b.db()
	if err != nil {
		return err
	}
	if _, err := db.Exec(`UPDATE channel_mappings SET is_active = 0, updated_at = ? WHERE platform = ? AND external_chat_id = ? AND external_user_id = ?`, isoNow(), platform, chatID, userID); err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE channel_mappings SET is_active = 1, updated_at = ? WHERE platform = ? AND external_chat_id = ? AND external_user_id = ? AND thread_id = ?`, isoNow(), platform, chatID, userID, threadID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		now := isoNow()
		_, err = db.Exec(`INSERT INTO channel_mappings (id, platform, external_chat_id, external_user_id, thread_id, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
			dbrow.NewID(), platform, chatID, userID, threadID, now, now)
	}
	return err
}

type mapping struct {
	threadID string
	isActive bool
}

// userMappings is getChannelMappingsForUser('weixin', userId) (updatedAt desc).
func (b *Bot) userMappings(userID string) ([]mapping, error) {
	db, err := b.db()
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT thread_id, is_active FROM channel_mappings WHERE platform = ? AND external_user_id = ? ORDER BY updated_at DESC`, platform, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mapping
	for rows.Next() {
		var m mapping
		var active sql.NullInt64
		if err := rows.Scan(&m.threadID, &active); err != nil {
			return nil, err
		}
		m.isActive = active.Valid && active.Int64 != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

// --- threads, messages, settings ---

type threadRow struct {
	title        sql.NullString
	model        sql.NullString
	workspaceID  sql.NullString
	isGenerating bool
}

// thread is getThreadById (nil: none).
func (b *Bot) thread(id string) (*threadRow, error) {
	db, err := b.db()
	if err != nil {
		return nil, err
	}
	var t threadRow
	var gen sql.NullInt64
	err = db.QueryRow(`SELECT title, model, workspace_id, is_generating FROM chat_threads WHERE id = ?`, id).Scan(&t.title, &t.model, &t.workspaceID, &gen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.isGenerating = gen.Valid && gen.Int64 != 0
	return &t, nil
}

// createThread is databaseService.createThread in Node.
func (b *Bot) createThread(title string, model, workspaceID, parentThreadID any) (string, error) {
	if id, err := b.goCreateThread(title, model, workspaceID, parentThreadID); !errors.Is(err, chanops.ErrNode) {
		return id, err
	}
	v, err := b.call("create-thread", obj("title", title, "model", model, "workspaceId", workspaceID, "parentThreadId", parentThreadID))
	if err != nil {
		return "", err
	}
	id := str(get(v, "id"))
	if id == "" {
		return "", errors.New("create-thread: no id")
	}
	return id, nil
}

// row is one getMessagesByThreadId row: its id and parsed message.
type row struct {
	id  string
	msg *jsonx.Object
}

// threadMessages is databaseService.getMessagesByThreadId(threadId) filtered
// to top-level (non-subagent) rows, each row's message parsed.
func (b *Bot) threadMessages(threadID string) ([]row, error) {
	db, err := b.db()
	if err != nil {
		return nil, err
	}
	rows, err := threadshttp.ThreadMessages(db, threadID)
	if err != nil {
		return nil, err
	}
	out := make([]row, 0, len(rows))
	for _, r := range rows {
		if jsonx.Truthy(get(r, "parentToolCallId")) {
			continue
		}
		msg := get(r, "message")
		if s, ok := msg.(string); ok {
			v, err := jsonx.Parse([]byte(s))
			if err != nil {
				return nil, err
			}
			msg = v
		}
		m, _ := jsonx.AsObject(msg)
		out = append(out, row{id: jsonx.ToString(get(r, "id")), msg: m})
	}
	return out, nil
}

func parts(msg *jsonx.Object) []any {
	if msg == nil {
		return nil
	}
	p, _ := msg.Val("parts").([]any)
	return p
}

// settings is JSON.parse(databaseService.getSettings().settingsData).
func (b *Bot) settings() *jsonx.Object {
	if b.s.cfg.Settings == nil {
		return jsonx.NewObject()
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	o, err := b.s.cfg.Settings(ctx)
	if err != nil || o == nil {
		return jsonx.NewObject()
	}
	return o
}

// or is a || b.
func or(vs ...any) any {
	for _, v := range vs {
		if jsonx.Truthy(v) {
			return v
		}
	}
	if len(vs) == 0 {
		return nil
	}
	return vs[len(vs)-1]
}
