package bots

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
)

// BotRoomMemberView is a bot participating in a collaborative Room.
type BotRoomMemberView struct {
	BotID       string  `json:"botId"`
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Avatar      *string `json:"avatar,omitempty"`
	Color       string  `json:"color"`
	Description string  `json:"description"`
	Role        string  `json:"role"` // lead | member | reviewer
	Enabled     bool    `json:"enabled"`
	JoinedAt    string  `json:"joinedAt"`
}

// BotRoomRuntime is live floor scheduling state for a Room.
type BotRoomRuntime struct {
	SpeakingBotID       *string  `json:"speakingBotId,omitempty"`
	QueuedBotIDs        []string `json:"queuedBotIds"`
	ConsecutiveBotTurns int      `json:"consecutiveBotTurns"`
}

// BotRoomSummary is the wire shape returned by /api/rooms*.
type BotRoomSummary struct {
	ThreadID            string              `json:"threadId"`
	Title               string              `json:"title"`
	Description         string              `json:"description"`
	Mode                string              `json:"mode"` // group (old rooms: manual | lead | roundtable)
	LeadBotID           *string             `json:"leadBotId,omitempty"`
	MaxConsecutiveTurns int                 `json:"maxConsecutiveTurns"`
	BudgetUsd           *float64            `json:"budgetUsd,omitempty"`
	SpentUsd            float64             `json:"spentUsd"`
	Paused              bool                `json:"paused"`
	PauseReason         *string             `json:"pauseReason,omitempty"`
	ActiveGoalID        *string             `json:"activeGoalId,omitempty"`
	CreatedAt           string              `json:"createdAt"`
	UpdatedAt           string              `json:"updatedAt"`
	Members             []BotRoomMemberView `json:"members"`
	Goal                *BotGoal            `json:"goal,omitempty"`
	Runtime             BotRoomRuntime      `json:"runtime"`
}

// CreateRoomInput creates a new collaborative Bot Room bound 1:1 to a thread.
type CreateRoomInput struct {
	Title               string   `json:"title"`
	Description         string   `json:"description,omitempty"`
	Mode                string   `json:"mode,omitempty"`
	MemberBotIDs        []string `json:"memberBotIds,omitempty"`
	LeadBotID           string   `json:"leadBotId,omitempty"`
	ReviewerBotIDs      []string `json:"reviewerBotIds,omitempty"`
	MaxConsecutiveTurns int      `json:"maxConsecutiveTurns,omitempty"`
	BudgetUsd           *float64 `json:"budgetUsd,omitempty"`
	WorkspaceID         string   `json:"workspaceId,omitempty"`
}

// UpdateRoomInput patches room metadata and controls.
type UpdateRoomInput struct {
	Title               *string
	Description         *string
	Mode                *string
	LeadBotID           *string
	ClearLead           bool
	MaxConsecutiveTurns *int
	BudgetUsd           *float64
	ClearBudget         bool
	Paused              *bool
	PauseReason         *string
	ClearPauseReason    bool
}

// StartBotTurnOpts launches one bot turn on a room or Team channel thread.
type StartBotTurnOpts struct {
	ThreadID         string
	Model            string
	BotID            string
	RoomThreadID     string
	Source           string // "bot-room" | "team-bot"
	EphemeralContext string
}

// DispatchGoalTaskInput requests a background run for one goal task.
type DispatchGoalTaskInput struct {
	Title          string
	Task           string
	BotID          string
	RoomThreadID   string
	GoalTaskID     string
	SourceThreadID string
	Model          string
}

// DispatchedRunInfo summarizes a dispatched background run.
type DispatchedRunInfo struct {
	ID       string
	ThreadID string
	Status   string
	Raw      any
}

// RoomHost decouples Orchestrator from server-go's concrete server/threads types.
type RoomHost interface {
	CreateRoomThread(ctx context.Context, title, model, workspaceID string) (string, error)
	RenameThread(ctx context.Context, threadID, title string)
	DeleteThread(ctx context.Context, threadID string)
	ThreadModel(ctx context.Context, threadID string) string
	DefaultModel(ctx context.Context) string
	IsGenerating(threadID string) bool
	StopGeneration(threadID string)
	StartBotTurn(ctx context.Context, opts StartBotTurnOpts) error
	PostRoomMessage(ctx context.Context, threadID, text string, botAuthor *BotAuthorMeta, personalMeta map[string]any, source string) string
	MessageText(ctx context.Context, messageID string) string
	RecentTranscript(ctx context.Context, threadID string, limit int) string
	// RoomLog returns the newest limit visible messages of a room, oldest
	// first, without hidden (held, passed, repeated) or empty rows.
	RoomLog(ctx context.Context, threadID string, limit int) []RoomLine
	RepeatOf(ctx context.Context, threadID, messageID string) string
	HideMessage(ctx context.Context, messageID, reason string)
	SmallText(ctx context.Context, system, prompt, model string) string
	CostOf(ctx context.Context, model string, usage map[string]any) float64
	Broadcast(ctx context.Context, typ string, data any)
	DispatchTask(ctx context.Context, in DispatchGoalTaskInput) (*DispatchedRunInfo, error)
}

type floorState struct {
	queue               []string
	speakingBotID       string
	consecutiveBotTurns int
	consecutivePasses   int
	pumping             bool
	kind                string // "room" | "team"
	maxTurns            int
	teamContext         string
	// Room group-chat state.
	turnMark string            // newest room message when the current turn started
	holds    map[string]int    // replies held for newer messages, per bot
	seen     map[string]string // newest room message each bot has looked at
	rewake   map[string]string // held bots that re-read without triage, with why
	// A relay stalled when the bot whose step was next misjudged it done
	// while a teammate's check named it (yetone, room "All", 0.4.2893: 别 …
	// 笑, then silence). Per bot, the room state (newest message id) at
	// which its own check let it sleep, and at which a teammate named it.
	declined   map[string]string
	nominated  map[string]string // botID → mark + "\x00" + who named it
	preempting bool              // a human message stopped the speaking bot
}

var (
	// group is the human-like group chat every new room uses; lead,
	// roundtable and manual are kept only so old rooms read back unchanged.
	validRoomModes  = map[string]bool{"group": true, "manual": true, "lead": true, "roundtable": true}
	roomPumpTimeout = 15 * time.Second
	validRoles      = map[string]bool{"lead": true, "member": true, "reviewer": true}
	jsonObjRE       = regexp.MustCompile(`\{[\s\S]*\}`)
)

func clampTurnCap(n, fallback int) int {
	if n <= 0 {
		return fallback
	}
	if n > 20 {
		return 20
	}
	return n
}

// Orchestrator schedules multi-bot Rooms, Team-channel bots, and Goal DAG execution.
type Orchestrator struct {
	Registry *Registry
	Goals    *GoalBoard
	Tokens   *TurnTokenStore

	mu     sync.Mutex
	host   RoomHost
	floors map[string]*floorState
}

// NewOrchestrator constructs an Orchestrator with its own GoalBoard and TurnTokenStore.
func NewOrchestrator(reg *Registry) *Orchestrator {
	o := &Orchestrator{
		Registry: reg,
		Goals:    NewGoalBoard(reg),
		Tokens:   NewTurnTokenStore(),
		floors:   make(map[string]*floorState),
	}
	o.Goals.SetOnChange(func(roomThreadID string) {
		o.emitRoomChanged(context.Background(), roomThreadID)
	})
	return o
}

// Attach connects the server host implementation.
func (o *Orchestrator) Attach(host RoomHost) {
	o.mu.Lock()
	o.host = host
	o.mu.Unlock()
}

func (o *Orchestrator) getHost() RoomHost {
	o.mu.Lock()
	h := o.host
	o.mu.Unlock()
	return h
}

func (o *Orchestrator) emitRoomChanged(ctx context.Context, threadID string) {
	if h := o.getHost(); h != nil {
		if threadID != "" {
			h.Broadcast(ctx, "room_state_changed", map[string]any{"threadId": threadID})
		} else {
			h.Broadcast(ctx, "room_state_changed", map[string]any{})
		}
	}
}

// SpeakingBotID returns the currently speaking bot ID for threadID ("" if none).
func (o *Orchestrator) SpeakingBotID(threadID string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if fl := o.floors[threadID]; fl != nil {
		return fl.speakingBotID
	}
	return ""
}

// IsRoom reports whether threadID is a Bot Room.
func (o *Orchestrator) IsRoom(ctx context.Context, threadID string) bool {
	if threadID == "" {
		return false
	}
	db, err := o.Registry.db(ctx)
	if err != nil {
		return false
	}
	var one int
	return db.QueryRowContext(ctx, `SELECT 1 FROM bot_rooms WHERE thread_id = ? LIMIT 1`, threadID).Scan(&one) == nil
}

// ListRooms lists all Bot Rooms newest-updated first.
func (o *Orchestrator) ListRooms(ctx context.Context) ([]BotRoomSummary, error) {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT thread_id FROM bot_rooms ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]BotRoomSummary, 0, len(ids))
	for _, id := range ids {
		if r, err := o.GetRoom(ctx, id); err == nil && r != nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

// GetRoom returns a single hydrated BotRoomSummary or nil.
func (o *Orchestrator) GetRoom(ctx context.Context, threadID string) (*BotRoomSummary, error) {
	if threadID == "" {
		return nil, nil
	}
	db, err := o.Registry.db(ctx)
	if err != nil {
		return nil, err
	}
	var r BotRoomSummary
	var leadID, pauseReason, activeGoal sql.NullString
	var budget sql.NullFloat64
	var paused int
	err = db.QueryRowContext(ctx, `
		SELECT thread_id, title, description, mode, lead_bot_id, max_consecutive_turns,
		       budget_usd, spent_usd, paused, pause_reason, active_goal_id, created_at, updated_at
		FROM bot_rooms WHERE thread_id = ? LIMIT 1`, threadID).Scan(
		&r.ThreadID, &r.Title, &r.Description, &r.Mode, &leadID, &r.MaxConsecutiveTurns,
		&budget, &r.SpentUsd, &paused, &pauseReason, &activeGoal, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !validRoomModes[r.Mode] {
		r.Mode = "group"
	}
	r.Paused = paused != 0
	if leadID.Valid && leadID.String != "" {
		v := leadID.String
		r.LeadBotID = &v
	}
	if budget.Valid && !math.IsNaN(budget.Float64) {
		v := budget.Float64
		r.BudgetUsd = &v
	}
	if pauseReason.Valid && pauseReason.String != "" {
		v := pauseReason.String
		r.PauseReason = &v
	}
	if activeGoal.Valid && activeGoal.String != "" {
		v := activeGoal.String
		r.ActiveGoalID = &v
	}

	mrows, err := db.QueryContext(ctx, `SELECT bot_id, role, joined_at FROM bot_room_members WHERE room_thread_id = ? ORDER BY joined_at ASC, rowid ASC`, threadID)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	r.Members = []BotRoomMemberView{}
	for mrows.Next() {
		var botID, role, joinedAt string
		if err := mrows.Scan(&botID, &role, &joinedAt); err != nil {
			return nil, err
		}
		bot, _ := o.Registry.GetBot(ctx, botID)
		if bot == nil {
			continue
		}
		if !validRoles[role] {
			role = "member"
		}
		r.Members = append(r.Members, BotRoomMemberView{
			BotID: bot.ID, Slug: bot.Slug, Name: bot.Name, Avatar: bot.Avatar,
			Color: bot.Color, Description: bot.Description, Role: role,
			Enabled: bot.Enabled, JoinedAt: joinedAt,
		})
	}
	r.Goal, _ = o.Goals.GetActiveGoal(ctx, threadID)

	o.mu.Lock()
	fl := o.floors[threadID]
	r.Runtime.QueuedBotIDs = []string{}
	if fl != nil {
		if fl.speakingBotID != "" {
			sp := fl.speakingBotID
			r.Runtime.SpeakingBotID = &sp
		}
		r.Runtime.QueuedBotIDs = append([]string{}, fl.queue...)
		r.Runtime.ConsecutiveBotTurns = fl.consecutiveBotTurns
	}
	o.mu.Unlock()
	return &r, nil
}

// CreateRoom creates a thread and binds a Bot Room + member roster to it.
func (o *Orchestrator) CreateRoom(ctx context.Context, in CreateRoomInput) (*BotRoomSummary, error) {
	host := o.getHost()
	if host == nil {
		return nil, berr(503, "Room orchestrator is not ready")
	}
	db, err := o.Registry.db(ctx)
	if err != nil {
		return nil, err
	}
	defBot, err := o.Registry.EnsureDefaultBot(ctx, "")
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(in.Title)
	if len(title) > 120 {
		title = title[:120]
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 600 {
		desc = desc[:600]
	}
	// Every new room is a group chat; a mode sent by an old client is ignored.
	mode := "group"
	maxTurns := clampTurnCap(in.MaxConsecutiveTurns, 8)
	var budgetVal any
	if in.BudgetUsd != nil && !math.IsNaN(*in.BudgetUsd) && *in.BudgetUsd >= 0 {
		budgetVal = *in.BudgetUsd
	}

	reqIDs := in.MemberBotIDs
	if len(reqIDs) == 0 {
		reqIDs = []string{DefaultBotID}
	}
	var resolved []BotProfile
	seen := map[string]bool{}
	for _, ref := range reqIDs {
		b, err := o.Registry.GetBot(ctx, ref)
		if err != nil {
			return nil, err
		}
		if b == nil {
			return nil, berr(404, fmt.Sprintf("Unknown bot: %s", ref))
		}
		if !seen[b.ID] {
			seen[b.ID] = true
			resolved = append(resolved, *b)
		}
	}
	if len(resolved) == 0 && defBot != nil {
		resolved = append(resolved, *defBot)
	}

	// A group chat has no lead: every member is equal, the creator (the
	// human) is implicit, and a lead sent by an old client is ignored.
	reviewers := map[string]bool{}
	for _, ref := range in.ReviewerBotIDs {
		if rb, _ := o.Registry.GetBot(ctx, ref); rb != nil {
			reviewers[rb.ID] = true
		}
	}

	if title == "" {
		names := make([]string, 0, len(resolved))
		for _, b := range resolved {
			names = append(names, b.Name)
		}
		title = GroupRoomTitle(names)
		if len([]rune(title)) > 120 {
			title = string([]rune(title)[:120])
		}
		if title == "" {
			title = "Group"
		}
	}

	model := host.DefaultModel(ctx)
	for _, b := range resolved {
		if b.Model != nil && *b.Model != "" {
			model = *b.Model
			break
		}
	}
	wsID := in.WorkspaceID
	for _, b := range resolved {
		if wsID != "" {
			break
		}
		if b.WorkspaceID != nil {
			wsID = *b.WorkspaceID
		}
	}
	threadID, err := host.CreateRoomThread(ctx, title, model, wsID)
	if err != nil {
		return nil, err
	}

	now := nowISO()
	_, err = db.ExecContext(ctx, `
		INSERT INTO bot_rooms (
			thread_id, title, description, mode, lead_bot_id, max_consecutive_turns,
			budget_usd, spent_usd, paused, pause_reason, active_goal_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, NULL, NULL, ?, ?)`,
		threadID, title, desc, mode, nil, maxTurns, budgetVal, now, now,
	)
	if err != nil {
		return nil, err
	}
	for _, b := range resolved {
		role := "member"
		if reviewers[b.ID] {
			role = "reviewer"
		}
		_, _ = db.ExecContext(ctx, `INSERT INTO bot_room_members (room_thread_id, bot_id, role, joined_at) VALUES (?, ?, ?, ?)`, threadID, b.ID, role, now)
	}
	o.emitRoomChanged(ctx, threadID)
	return o.GetRoom(ctx, threadID)
}

// UpdateRoom patches room title, mode, limits, budget, lead, or pause state.
func (o *Orchestrator) UpdateRoom(ctx context.Context, threadID string, in UpdateRoomInput) (*BotRoomSummary, error) {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := o.GetRoom(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, berr(404, "Bot room not found")
	}

	title := existing.Title
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if len(t) > 120 {
			t = t[:120]
		}
		if t == "" {
			return nil, berr(400, "Room title cannot be empty")
		}
		title = t
	}
	desc := existing.Description
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		if len(d) > 600 {
			d = d[:600]
		}
		desc = d
	}
	mode := existing.Mode
	if in.Mode != nil && validRoomModes[*in.Mode] {
		mode = *in.Mode
	}
	leadID := existing.LeadBotID
	if in.ClearLead || mode == "group" {
		leadID = nil
	} else if in.LeadBotID != nil {
		if *in.LeadBotID == "" {
			leadID = nil
		} else {
			lb, err := o.Registry.GetBot(ctx, *in.LeadBotID)
			if err != nil {
				return nil, err
			}
			if lb == nil {
				return nil, berr(404, fmt.Sprintf("Unknown lead bot: %s", *in.LeadBotID))
			}
			v := lb.ID
			leadID = &v
			_, _ = o.AddMember(ctx, threadID, lb.ID, "lead")
		}
	}
	maxTurns := existing.MaxConsecutiveTurns
	if in.MaxConsecutiveTurns != nil {
		maxTurns = clampTurnCap(*in.MaxConsecutiveTurns, existing.MaxConsecutiveTurns)
	}
	budget := existing.BudgetUsd
	if in.ClearBudget {
		budget = nil
	} else if in.BudgetUsd != nil && !math.IsNaN(*in.BudgetUsd) && *in.BudgetUsd >= 0 {
		v := *in.BudgetUsd
		budget = &v
	}
	paused := existing.Paused
	if in.Paused != nil {
		paused = *in.Paused
	}
	pauseReason := existing.PauseReason
	if in.ClearPauseReason {
		pauseReason = nil
	} else if in.PauseReason != nil {
		v := strings.TrimSpace(*in.PauseReason)
		if v == "" {
			pauseReason = nil
		} else {
			pauseReason = &v
		}
	} else if !paused {
		pauseReason = nil
	}

	var budgetVal any
	if budget != nil {
		budgetVal = *budget
	}
	now := nowISO()
	_, err = db.ExecContext(ctx, `
		UPDATE bot_rooms SET
			title = ?, description = ?, mode = ?, lead_bot_id = ?,
			max_consecutive_turns = ?, budget_usd = ?, paused = ?, pause_reason = ?, updated_at = ?
		WHERE thread_id = ?`,
		title, desc, mode, nullStrPtr(leadID), maxTurns, budgetVal, boolInt(paused), nullStrPtr(pauseReason), now, threadID,
	)
	if err != nil {
		return nil, err
	}
	if title != existing.Title {
		if h := o.getHost(); h != nil {
			h.RenameThread(ctx, threadID, title)
		}
	}
	if paused {
		o.mu.Lock()
		if fl := o.floors[threadID]; fl != nil {
			fl.queue = nil
		}
		o.mu.Unlock()
	}
	o.emitRoomChanged(ctx, threadID)
	return o.GetRoom(ctx, threadID)
}

// DeleteRoom removes the room record and optionally the underlying chat thread.
func (o *Orchestrator) DeleteRoom(ctx context.Context, threadID string, deleteThread bool) error {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return err
	}
	if !o.IsRoom(ctx, threadID) {
		return berr(404, "Bot room not found")
	}
	o.mu.Lock()
	delete(o.floors, threadID)
	o.mu.Unlock()
	if _, err := db.ExecContext(ctx, `DELETE FROM bot_rooms WHERE thread_id = ?`, threadID); err != nil {
		return err
	}
	if deleteThread {
		if h := o.getHost(); h != nil {
			h.DeleteThread(ctx, threadID)
		}
	}
	o.emitRoomChanged(ctx, threadID)
	return nil
}

// roomMode is a room's stored mode, "" when it is not a room.
func (o *Orchestrator) roomMode(ctx context.Context, threadID string) string {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return ""
	}
	var mode string
	_ = db.QueryRowContext(ctx, `SELECT mode FROM bot_rooms WHERE thread_id = ?`, threadID).Scan(&mode)
	return mode
}

// AddMember adds a bot to a room or updates its role.
func (o *Orchestrator) AddMember(ctx context.Context, threadID, botIDOrSlug, role string) (*BotRoomSummary, error) {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return nil, err
	}
	if !o.IsRoom(ctx, threadID) {
		return nil, berr(404, "Bot room not found")
	}
	bot, err := o.Registry.GetBot(ctx, botIDOrSlug)
	if err != nil {
		return nil, err
	}
	if bot == nil {
		return nil, berr(404, fmt.Sprintf("Unknown bot: %s", botIDOrSlug))
	}
	if !validRoles[role] {
		role = "member"
	}
	if role == "lead" && o.roomMode(ctx, threadID) == "group" {
		role = "member"
	}
	now := nowISO()
	var one int
	err = db.QueryRowContext(ctx, `SELECT 1 FROM bot_room_members WHERE room_thread_id = ? AND bot_id = ?`, threadID, bot.ID).Scan(&one)
	if err == nil {
		_, err = db.ExecContext(ctx, `UPDATE bot_room_members SET role = ? WHERE room_thread_id = ? AND bot_id = ?`, role, threadID, bot.ID)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO bot_room_members (room_thread_id, bot_id, role, joined_at) VALUES (?, ?, ?, ?)`, threadID, bot.ID, role, now)
	}
	if err != nil {
		return nil, err
	}
	if role == "lead" {
		_, _ = db.ExecContext(ctx, `UPDATE bot_room_members SET role = 'member' WHERE room_thread_id = ? AND bot_id != ? AND role = 'lead'`, threadID, bot.ID)
		_, _ = db.ExecContext(ctx, `UPDATE bot_rooms SET lead_bot_id = ?, updated_at = ? WHERE thread_id = ?`, bot.ID, now, threadID)
	} else {
		_, _ = db.ExecContext(ctx, `UPDATE bot_rooms SET updated_at = ? WHERE thread_id = ?`, now, threadID)
	}
	o.emitRoomChanged(ctx, threadID)
	return o.GetRoom(ctx, threadID)
}

// RemoveMember removes a bot from a room.
func (o *Orchestrator) RemoveMember(ctx context.Context, threadID, botIDOrSlug string) (*BotRoomSummary, error) {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return nil, err
	}
	room, err := o.GetRoom(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if room == nil {
		return nil, berr(404, "Bot room not found")
	}
	targetID := botIDOrSlug
	if b, _ := o.Registry.GetBot(ctx, botIDOrSlug); b != nil {
		targetID = b.ID
	}
	_, _ = db.ExecContext(ctx, `DELETE FROM bot_room_members WHERE room_thread_id = ? AND bot_id = ?`, threadID, targetID)
	if room.LeadBotID != nil && *room.LeadBotID == targetID {
		var next any
		for _, m := range room.Members {
			if m.BotID != targetID {
				next = m.BotID
				break
			}
		}
		_, _ = db.ExecContext(ctx, `UPDATE bot_rooms SET lead_bot_id = ?, updated_at = ? WHERE thread_id = ?`, next, nowISO(), threadID)
	}
	o.mu.Lock()
	if fl := o.floors[threadID]; fl != nil {
		var keep []string
		for _, q := range fl.queue {
			if q != targetID {
				keep = append(keep, q)
			}
		}
		fl.queue = keep
	}
	o.mu.Unlock()
	o.emitRoomChanged(ctx, threadID)
	return o.GetRoom(ctx, threadID)
}

// PauseRoom pauses floor progression in a room.
func (o *Orchestrator) PauseRoom(ctx context.Context, threadID, reason string) (*BotRoomSummary, error) {
	p := true
	r := strings.TrimSpace(reason)
	if r == "" {
		r = "Paused by user"
	}
	return o.UpdateRoom(ctx, threadID, UpdateRoomInput{Paused: &p, PauseReason: &r})
}

// ResumeRoom unpauses a room, resets its counters, and wakes the members
// (nextBotID, when given, goes first).
func (o *Orchestrator) ResumeRoom(ctx context.Context, threadID, nextBotID string) (*BotRoomSummary, error) {
	p := false
	room, err := o.UpdateRoom(ctx, threadID, UpdateRoomInput{Paused: &p, ClearPauseReason: true})
	if err != nil {
		return nil, err
	}
	var first []string
	if nextBotID != "" {
		if b, _ := o.Registry.GetBot(ctx, nextBotID); b != nil {
			first = []string{b.ID}
		}
	}
	o.mu.Lock()
	fl := o.floorForLocked(threadID, "room", room.MaxConsecutiveTurns)
	fl.consecutiveBotTurns = 0
	fl.consecutivePasses = 0
	o.mu.Unlock()
	o.wakeRoom(ctx, room, "", first)
	go o.pump(context.Background(), threadID)
	return o.GetRoom(ctx, threadID)
}

// ── Floor Scheduling ────────────────────────────────────────────────────

// wakeRoom puts every enabled member except authorBotID in line to glance at
// the room, with first (mentioned bots) at the front. It does not pump.
func (o *Orchestrator) wakeRoom(ctx context.Context, room *BotRoomSummary, authorBotID string, first []string) {
	members := o.memberProfiles(ctx, room)
	enabled := map[string]bool{}
	for _, b := range members {
		enabled[b.ID] = true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	fl := o.floorForLocked(room.ThreadID, "room", room.MaxConsecutiveTurns)
	var front []string
	for _, id := range first {
		if id != authorBotID && enabled[id] && !containsStr(front, id) {
			front = append(front, id)
		}
	}
	var rest []string
	for _, id := range fl.queue {
		if id != authorBotID && !containsStr(front, id) {
			rest = append(rest, id)
		}
	}
	for _, b := range members {
		if b.ID != authorBotID && !containsStr(front, b.ID) && !containsStr(rest, b.ID) {
			rest = append(rest, b.ID)
		}
	}
	fl.queue = nil
	for _, id := range append(front, rest...) {
		enqueueLocked(fl, id)
	}
}

func containsStr(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func botIDs(bs []BotProfile) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.ID
	}
	return out
}

// OnUserMessage handles a human message in a Bot Room: it stops the bot that
// is speaking, resets the room's counters, and wakes every member, the ones
// the human named first. Each of them still decides whether to speak.
func (o *Orchestrator) OnUserMessage(ctx context.Context, threadID, text string) error {
	room, err := o.GetRoom(ctx, threadID)
	if err != nil || room == nil {
		return err
	}
	members := o.memberProfiles(ctx, room)
	if len(members) == 0 {
		return nil
	}
	if room.Paused {
		p := false
		_, _ = o.UpdateRoom(ctx, threadID, UpdateRoomInput{Paused: &p, ClearPauseReason: true})
	}
	host := o.getHost()

	o.mu.Lock()
	fl := o.floorForLocked(threadID, "room", room.MaxConsecutiveTurns)
	fl.queue = nil
	fl.consecutiveBotTurns = 0
	fl.consecutivePasses = 0
	fl.holds = nil
	fl.rewake = nil
	fl.declined = nil
	fl.nominated = nil
	stopping := host != nil && host.IsGenerating(threadID)
	if stopping {
		fl.preempting = true
		// The stopped bot is woken with the rest to read the new message.
		fl.speakingBotID = ""
	}
	o.mu.Unlock()

	o.wakeRoom(ctx, room, "", botIDs(ExtractMentionedBots(text, members, "", 3, false)))

	// Decouple pump from ctx so a slow caller cannot hand an already-expired
	// deadline into GetRoom / StartBotTurn (Discord: Lifesign).
	pumpCtx, pumpCancel := context.WithTimeout(context.WithoutCancel(ctx), roomPumpTimeout)
	defer pumpCancel()
	o.emitRoomChanged(pumpCtx, threadID)
	if stopping {
		// Human priority: stop the speaking bot. Its generation_stopped frame
		// wakes the room; if that never comes, wake it after a short wait.
		host.StopGeneration(threadID)
		time.AfterFunc(roomPreemptWait, func() {
			o.mu.Lock()
			late := fl.preempting
			fl.preempting = false
			o.mu.Unlock()
			if late {
				o.pump(context.Background(), threadID)
			}
		})
		return nil
	}
	o.pump(pumpCtx, threadID)
	return nil
}

// OnBotPost posts an attributed update from a bot into a Room and wakes the
// other members, like any group-chat message.
func (o *Orchestrator) OnBotPost(ctx context.Context, roomThreadID, fromBotID, text string, noticeMeta map[string]any) (string, error) {
	host := o.getHost()
	if host == nil {
		return "", berr(503, "Room orchestrator is not ready")
	}
	room, err := o.GetRoom(ctx, roomThreadID)
	if err != nil {
		return "", err
	}
	if room == nil {
		return "", berr(404, "Bot room not found")
	}
	bot, err := o.Registry.GetBot(ctx, fromBotID)
	if err != nil {
		return "", err
	}
	if bot == nil {
		return "", berr(404, fmt.Sprintf("Unknown bot: %s", fromBotID))
	}
	clean := strings.TrimSpace(text)
	if clean == "" {
		return "", berr(400, "Message text is required")
	}
	author := o.Registry.AuthorOf(bot)
	msgID := host.PostRoomMessage(ctx, roomThreadID, clean, &author, noticeMeta, "room-post")

	if !room.Paused {
		members := o.memberProfiles(ctx, room)
		o.wakeRoom(ctx, room, bot.ID, botIDs(ExtractMentionedBots(clean, members, bot.ID, 3, false)))
		go o.pump(context.Background(), roomThreadID)
	}
	return msgID, nil
}

// TeamChannelPostOpts describes an incoming Team channel post.
type TeamChannelPostOpts struct {
	ThreadID   string
	Text       string
	AuthorName string
	Quote      string
}

// HandleTeamChannelPost routes a Team channel post to bots joined to that channel.
// Returns (handled, chosenBots).
func (o *Orchestrator) HandleTeamChannelPost(ctx context.Context, opts TeamChannelPostOpts) (bool, []BotProfile) {
	entries, err := o.Registry.ListBotsInGroup(ctx, "team_channel", "team", opts.ThreadID)
	if err != nil || len(entries) == 0 {
		return false, nil
	}
	candidates := make([]BotProfile, len(entries))
	for i, e := range entries {
		candidates[i] = e.Bot
	}
	chosen := ExtractMentionedBots(opts.Text, candidates, "", 3, false)
	if len(chosen) == 0 {
		for _, e := range entries {
			if e.Membership.Mode == "active" {
				chosen = []BotProfile{e.Bot}
				break
			}
		}
	}
	if len(chosen) == 0 {
		return false, nil
	}
	lines := []string{
		"<team_channel>",
		"You are participating in a shared Alma Team channel.",
		"The latest post is from teammate: " + opts.AuthorName + ".",
	}
	if opts.Quote != "" {
		lines = append(lines, "They are replying to this quoted passage:\n\"\"\"\n"+opts.Quote+"\n\"\"\"")
	}
	lines = append(lines,
		`Reply concisely in character. Only @mention another bot in the channel if you genuinely need their specialty. If you have nothing to add, reply "(no output)".`,
		"</team_channel>",
	)
	o.mu.Lock()
	fl := o.floorForLocked(opts.ThreadID, "team", 3)
	fl.queue = nil
	fl.consecutiveBotTurns = 0
	fl.consecutivePasses = 0
	fl.teamContext = strings.Join(lines, "\n")
	for _, b := range chosen {
		enqueueLocked(fl, b.ID)
	}
	o.mu.Unlock()
	go o.pump(context.Background(), opts.ThreadID)
	return true, chosen
}

// ObserveThreadEvent watches /ws/threads broadcast frames to advance bot floors.
func (o *Orchestrator) ObserveThreadEvent(frame []byte) {
	v, err := jsonx.Parse(frame)
	if err != nil {
		return
	}
	top, ok := jsonx.AsObject(v)
	if !ok {
		return
	}
	typ, _ := top.Val("type").(string)
	if typ != "generation_completed" && typ != "generation_stopped" && typ != "generation_error" {
		return
	}
	data, ok := jsonx.AsObject(top.Val("data"))
	if !ok || data == nil {
		return
	}
	threadID, _ := data.Val("threadId").(string)
	if threadID == "" {
		return
	}
	o.Tokens.RevokeByThread(threadID)

	ctx := context.Background()
	o.mu.Lock()
	fl := o.floors[threadID]
	o.mu.Unlock()
	isRoom := o.IsRoom(ctx, threadID)
	if fl == nil && !isRoom {
		return
	}
	if typ == "generation_stopped" || typ == "generation_error" {
		o.mu.Lock()
		resume := false
		if fl := o.floors[threadID]; fl != nil {
			fl.speakingBotID = ""
			fl.pumping = false
			switch {
			case fl.preempting:
				// A human message stopped this bot; the room it woke goes on.
				fl.preempting = false
				resume = true
			case typ == "generation_stopped":
				fl.queue = nil
			case isRoom:
				// One bot failed; the others woken with it still get to look.
				resume = len(fl.queue) > 0
			}
		}
		o.mu.Unlock()
		if isRoom {
			o.emitRoomChanged(ctx, threadID)
		}
		if resume {
			go o.pump(ctx, threadID)
		}
		return
	}
	go o.onTurnCompleted(ctx, threadID, data)
}

func (o *Orchestrator) onTurnCompleted(ctx context.Context, threadID string, data *jsonx.Object) {
	host := o.getHost()
	if host == nil {
		return
	}
	room, _ := o.GetRoom(ctx, threadID)
	o.mu.Lock()
	fl := o.floors[threadID]
	spokeBotID, mark := "", ""
	if fl != nil {
		spokeBotID = fl.speakingBotID
		mark = fl.turnMark
		fl.speakingBotID = ""
		fl.pumping = false
	}
	o.mu.Unlock()

	// Record spend.
	var cost float64
	if modelStr, _ := data.Val("model").(string); modelStr != "" {
		if usageObj, ok := jsonx.AsObject(data.Val("usage")); ok && usageObj != nil {
			if provID, _ := data.Val("providerId").(string); provID != "" && !strings.Contains(modelStr, ":") {
				modelStr = provID + ":" + modelStr
			}
			uMap := map[string]any{}
			for _, k := range usageObj.Keys() {
				uMap[k] = usageObj.Val(k)
			}
			cost = host.CostOf(ctx, modelStr, uMap)
		}
	}
	if cost > 0 {
		if spokeBotID != "" {
			o.Registry.RecordSpend(spokeBotID, cost)
		}
		if room != nil {
			o.recordRoomSpend(ctx, threadID, cost)
		}
	}

	msgID, _ := data.Val("assistantMessageId").(string)
	text := ""
	if msgID != "" {
		text = host.MessageText(ctx, msgID)
	}
	if fl == nil {
		return
	}
	o.mu.Lock()
	kind := fl.kind
	o.mu.Unlock()
	if kind == "team" {
		o.onTeamTurnCompleted(ctx, host, fl, threadID, msgID, spokeBotID, text)
		return
	}
	if room == nil {
		return
	}

	// Silence: a pass is hidden and wakes nobody.
	if personal.IsQuietRunReply(text) || strings.TrimSpace(text) == "" {
		if msgID != "" && text != "" {
			host.HideMessage(ctx, msgID, "pass")
		}
		o.mu.Lock()
		fl.consecutivePasses++
		o.mu.Unlock()
		o.pump(ctx, threadID)
		return
	}

	log := host.RoomLog(ctx, threadID, roomLogWindow)
	// Glance: a reply overtaken while it was written is held, and the bot
	// reads the room again before it says anything.
	if msgID != "" && spokeBotID != "" && roomOvertaken(log, mark, spokeBotID, msgID) {
		o.mu.Lock()
		if fl.holds == nil {
			fl.holds = map[string]int{}
		}
		held := fl.holds[spokeBotID] < roomMaxHolds
		if held {
			fl.holds[spokeBotID]++
			fl.queue = append([]string{spokeBotID}, removeStr(fl.queue, spokeBotID)...)
			if fl.rewake == nil {
				fl.rewake = map[string]string{}
			}
			fl.rewake[spokeBotID] = rewakeOvertaken
		}
		o.mu.Unlock()
		if held {
			host.HideMessage(ctx, msgID, "held")
			o.pump(ctx, threadID)
			return
		}
	}
	// Never say the same thing twice.
	dup := ""
	if msgID != "" {
		dup = roomRepeats(log, spokeBotID, msgID, text)
		if dup == "" {
			dup = host.RepeatOf(ctx, threadID, msgID)
		}
	}
	if dup != "" {
		host.HideMessage(ctx, msgID, dup)
		// The repeater reads the room once more: in a relay it took a step a
		// teammate had just posted, and with nobody else woken the chain
		// stopped there (yetone, room "all": 别, 别, 别, then silence).
		o.mu.Lock()
		if fl.holds == nil {
			fl.holds = map[string]int{}
		}
		if spokeBotID != "" && fl.holds[spokeBotID] < roomMaxHolds {
			fl.holds[spokeBotID]++
			fl.queue = append(removeStr(fl.queue, spokeBotID), spokeBotID)
			if fl.rewake == nil {
				fl.rewake = map[string]string{}
			}
			fl.rewake[spokeBotID] = rewakeRepeated
		}
		o.mu.Unlock()
		o.pump(ctx, threadID)
		return
	}

	o.mu.Lock()
	fl.consecutivePasses = 0
	fl.consecutiveBotTurns++
	if fl.holds != nil {
		delete(fl.holds, spokeBotID)
	}
	o.mu.Unlock()

	fresh, _ := o.GetRoom(ctx, threadID)
	if fresh == nil || fresh.Paused {
		o.mu.Lock()
		fl.queue = nil
		o.mu.Unlock()
		o.emitRoomChanged(ctx, threadID)
		return
	}
	if fresh.BudgetUsd != nil && fresh.SpentUsd >= *fresh.BudgetUsd {
		p := true
		reason := fmt.Sprintf("Room budget ($%.2f) reached", *fresh.BudgetUsd)
		_, _ = o.UpdateRoom(ctx, threadID, UpdateRoomInput{Paused: &p, PauseReason: &reason})
		host.PostRoomMessage(ctx, threadID,
			fmt.Sprintf("Room budget ($%.2f) reached — paused until you raise it or continue.", *fresh.BudgetUsd),
			nil, map[string]any{"type": "report", "status": "skipped", "title": "Room Budget"}, "room-system",
		)
		return
	}

	// Everyone else sees the new message; each decides whether to answer.
	members := o.memberProfiles(ctx, fresh)
	o.wakeRoom(ctx, fresh, spokeBotID, botIDs(ExtractMentionedBots(text, members, spokeBotID, 3, false)))
	o.DispatchReadyGoalTasks(ctx, threadID)
	o.emitRoomChanged(ctx, threadID)
	o.pump(ctx, threadID)
}

func removeStr(xs []string, x string) []string {
	var out []string
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// onTeamTurnCompleted chains Team-channel bots by @mention, as before rooms
// became group chats.
func (o *Orchestrator) onTeamTurnCompleted(ctx context.Context, host RoomHost, fl *floorState, threadID, msgID, spokeBotID, text string) {
	if personal.IsQuietRunReply(text) {
		if msgID != "" {
			host.HideMessage(ctx, msgID, "pass")
		}
		o.mu.Lock()
		hasMore := false
		fl.consecutivePasses++
		if fl.consecutivePasses >= 2 {
			fl.queue = nil
		} else {
			hasMore = len(fl.queue) > 0
		}
		o.mu.Unlock()
		if hasMore {
			o.pump(ctx, threadID)
		}
		return
	}
	if msgID != "" {
		if dup := host.RepeatOf(ctx, threadID, msgID); dup != "" {
			host.HideMessage(ctx, msgID, dup)
			o.mu.Lock()
			fl.queue = nil
			o.mu.Unlock()
			return
		}
	}
	o.mu.Lock()
	fl.consecutivePasses = 0
	fl.consecutiveBotTurns++
	turns := fl.consecutiveBotTurns
	maxTeam := fl.maxTurns
	o.mu.Unlock()
	if text != "" && turns < maxTeam {
		entries, _ := o.Registry.ListBotsInGroup(ctx, "team_channel", "team", threadID)
		cands := make([]BotProfile, len(entries))
		for i, e := range entries {
			cands[i] = e.Bot
		}
		mentioned := ExtractMentionedBots(text, cands, spokeBotID, 2, false)
		o.mu.Lock()
		for _, b := range mentioned {
			enqueueLocked(fl, b.ID)
		}
		o.mu.Unlock()
	}
	o.mu.Lock()
	shouldPump := len(fl.queue) > 0 && turns < maxTeam
	if !shouldPump {
		fl.queue = nil
	}
	o.mu.Unlock()
	if shouldPump {
		o.pump(ctx, threadID)
	}
}

// roomNominate settles a sleeping verdict against whose step the checks
// say is next, at the same room state (mark). A bot named as next — by its
// own check or by a teammate's, before or after its own — is woken, with the
// usual hold cap so it cannot loop; otherwise its sleep is recorded so a
// later teammate naming it wakes it. Returns the bot's final wake and note.
func (o *Orchestrator) roomNominate(fl *floorState, room *BotRoomSummary, bot *BotProfile, mark, next, note string) (bool, string) {
	nb := roomMemberBySlug(room, next)
	o.mu.Lock()
	defer o.mu.Unlock()
	if fl.declined == nil {
		fl.declined = map[string]string{}
	}
	if fl.nominated == nil {
		fl.nominated = map[string]string{}
	}
	if fl.holds == nil {
		fl.holds = map[string]int{}
	}
	if nb == bot.ID {
		// Its own check says the next step is its own: that is work.
		return true, note
	}
	if v, ok := fl.nominated[bot.ID]; ok && strings.HasPrefix(v, mark+"\x00") && fl.holds[bot.ID] < roomMaxHolds {
		delete(fl.nominated, bot.ID)
		fl.holds[bot.ID]++
		by := strings.TrimPrefix(v, mark+"\x00")
		log.Printf("[Room] %s in %s: woken, %s's check names it next", bot.Slug, room.ThreadID, by)
		return true, fmt.Sprintf(rewakeNominated, by)
	}
	fl.declined[bot.ID] = mark
	if nb == "" {
		return false, ""
	}
	if fl.declined[nb] == mark && fl.holds[nb] < roomMaxHolds && !slices.Contains(fl.queue, nb) {
		// The named bot already let itself sleep at this state: wake it now.
		fl.holds[nb]++
		fl.queue = append(fl.queue, nb)
		if fl.rewake == nil {
			fl.rewake = map[string]string{}
		}
		fl.rewake[nb] = fmt.Sprintf(rewakeNominated, bot.Name)
		delete(fl.declined, nb)
		log.Printf("[Room] %s in %s: woken again, %s's check names it next", next, room.ThreadID, bot.Slug)
	} else {
		fl.nominated[nb] = mark + "\x00" + bot.Name
	}
	return false, ""
}

// roomMemberBySlug is the id of the enabled member "@slug" (or "slug") names.
func roomMemberBySlug(room *BotRoomSummary, slug string) string {
	slug = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(slug), "@"))
	if room == nil || slug == "" {
		return ""
	}
	for _, m := range room.Members {
		if m.Enabled && strings.ToLower(m.Slug) == slug {
			return m.BotID
		}
	}
	return ""
}

func (o *Orchestrator) pump(ctx context.Context, threadID string) {
	host := o.getHost()
	if host == nil {
		return
	}
	o.mu.Lock()
	fl := o.floors[threadID]
	if fl == nil || fl.pumping || fl.preempting || len(fl.queue) == 0 {
		o.mu.Unlock()
		return
	}
	if host.IsGenerating(threadID) {
		o.mu.Unlock()
		return
	}
	// Claim the floor while candidates are gated, so a second pump cannot
	// start another turn on the same thread meanwhile.
	fl.pumping = true
	kind := fl.kind
	teamCtx := fl.teamContext
	o.mu.Unlock()
	release := func() {
		o.mu.Lock()
		fl.pumping = false
		fl.speakingBotID = ""
		o.mu.Unlock()
	}

	var room *BotRoomSummary
	if kind == "room" {
		var err error
		room, err = o.GetRoom(ctx, threadID)
		if err != nil {
			log.Printf("[Room] pump GetRoom %s: %v", threadID, err)
		}
		if room == nil || room.Paused {
			o.mu.Lock()
			fl.queue = nil
			o.mu.Unlock()
			release()
			if !host.IsGenerating(threadID) {
				errMsg := ""
				if err != nil {
					errMsg = err.Error()
				}
				o.clearRoomGenerating(context.WithoutCancel(ctx), host, threadID, errMsg)
			}
			return
		}
	}

	lastErr := ""
	for {
		o.mu.Lock()
		if len(fl.queue) == 0 || fl.preempting {
			o.mu.Unlock()
			release()
			if room != nil && !host.IsGenerating(threadID) {
				o.emitRoomChanged(ctx, threadID)
				o.clearRoomGenerating(ctx, host, threadID, lastErr)
			}
			return
		}
		nextBotID := fl.queue[0]
		fl.queue = fl.queue[1:]
		o.mu.Unlock()

		bot, _ := o.Registry.GetBot(ctx, nextBotID)
		if bot == nil || !bot.Enabled {
			continue
		}
		note, mark := "", ""
		var roomLog []RoomLine
		if room != nil {
			roomLog = host.RoomLog(ctx, threadID, roomLogWindow)
			if len(roomLog) > 0 {
				mark = roomLog[len(roomLog)-1].ID
			}
			o.mu.Lock()
			seenMark := fl.seen[bot.ID]
			again := fl.rewake[bot.ID]
			delete(fl.rewake, bot.ID)
			if mark != "" {
				// Whatever the gate decides, this bot has now looked at the room.
				if fl.seen == nil {
					fl.seen = map[string]string{}
				}
				fl.seen[bot.ID] = mark
			}
			o.mu.Unlock()
			if again != "" {
				note = again
			} else {
				wake, n, next := o.roomGateNext(ctx, host, room, bot, roomLog, seenMark, o.botTurnModel(ctx, host, bot, threadID))
				if !wake && mark != "" {
					wake, n = o.roomNominate(fl, room, bot, mark, next, n)
				}
				if !wake {
					continue
				}
				note = n
			}
		}
		if o.Registry.IsOverBudget(bot) {
			if room != nil && bot.DailyBudgetUsd != nil {
				host.PostRoomMessage(ctx, threadID,
					fmt.Sprintf("%s skipped (daily budget $%.2f reached).", bot.Name, *bot.DailyBudgetUsd),
					nil, map[string]any{"type": "message", "status": "skipped", "title": bot.Name, "botId": bot.ID}, "room-system",
				)
			}
			continue
		}
		model := o.botTurnModel(ctx, host, bot, threadID)
		if model == "" {
			log.Printf("[Room] skipping %s in %s: no model configured", bot.Slug, threadID)
			lastErr = "No model configured for this room or bot. Select a model or set a default model in Settings."
			continue
		}

		o.mu.Lock()
		if fl.preempting {
			// A human spoke while this bot was being gated; start over.
			o.mu.Unlock()
			release()
			return
		}
		fl.speakingBotID = bot.ID
		fl.turnMark = mark
		o.mu.Unlock()
		if room != nil {
			o.emitRoomChanged(ctx, threadID)
		}

		eph := teamCtx
		if kind == "room" && room != nil {
			eph = o.buildRoomPromptContext(ctx, room, bot, note, roomLog)
		} else if eph == "" {
			eph = "<team_channel>Respond concisely in character.</team_channel>"
		}
		src := "team-bot"
		roomID := ""
		if kind == "room" {
			src = "bot-room"
			roomID = threadID
		}
		if err := host.StartBotTurn(ctx, StartBotTurnOpts{
			ThreadID:         threadID,
			Model:            model,
			BotID:            bot.ID,
			RoomThreadID:     roomID,
			Source:           src,
			EphemeralContext: eph,
		}); err != nil {
			log.Printf("[Room] StartBotTurn failed for %s in %s: %v", bot.Slug, threadID, err)
			release()
			if room != nil {
				o.emitRoomChanged(ctx, threadID)
				if !host.IsGenerating(threadID) {
					o.clearRoomGenerating(ctx, host, threadID, err.Error())
				}
			}
		}
		return
	}
}

// botTurnModel is the model bot's turn in threadID runs on: its own, else the
// thread's, else the default.
func (o *Orchestrator) botTurnModel(ctx context.Context, host RoomHost, bot *BotProfile, threadID string) string {
	if bot.Model != nil && *bot.Model != "" {
		return *bot.Model
	}
	if m := host.ThreadModel(ctx, threadID); m != "" {
		return m
	}
	return host.DefaultModel(ctx)
}

func (o *Orchestrator) clearRoomGenerating(ctx context.Context, host RoomHost, threadID, errMsg string) {
	if host == nil || threadID == "" {
		return
	}
	host.Broadcast(ctx, "thread_generating", map[string]any{"id": threadID, "isGenerating": false, "reason": "reset"})
	if errMsg != "" {
		host.Broadcast(ctx, "generation_error", map[string]any{"threadId": threadID, "error": errMsg})
	}
}

// ── Goal Execution Automation ───────────────────────────────────────────

// ApproveAndStartGoal moves the active goal to executing and dispatches ready tasks.
func (o *Orchestrator) ApproveAndStartGoal(ctx context.Context, roomThreadID string) (*BotGoal, []DispatchedRunInfo, error) {
	goal, err := o.Goals.SetGoalStatus(ctx, roomThreadID, "executing")
	if err != nil {
		return nil, nil, err
	}
	dispatched := o.DispatchReadyGoalTasks(ctx, roomThreadID)
	fresh, _ := o.Goals.GetGoalByID(ctx, goal.ID)
	if fresh != nil {
		goal = fresh
	}
	return goal, dispatched, nil
}

// DispatchReadyGoalTasks launches background runs for all todo tasks whose deps are done.
func (o *Orchestrator) DispatchReadyGoalTasks(ctx context.Context, roomThreadID string) []DispatchedRunInfo {
	host := o.getHost()
	if host == nil {
		return nil
	}
	goal, err := o.Goals.GetActiveGoal(ctx, roomThreadID)
	if err != nil || goal == nil || goal.Status != "executing" {
		return nil
	}
	ready := o.Goals.FindReadyTasks(ctx, goal.ID)
	if len(ready) == 0 {
		return nil
	}
	room, _ := o.GetRoom(ctx, roomThreadID)
	allBots, _ := o.Registry.ListBots(ctx, true)
	botsByID := make(map[string]BotProfile, len(allBots))
	for _, b := range allBots {
		botsByID[b.ID] = b
	}
	goalBlock := o.Goals.FormatPromptBlock(ctx, roomThreadID, botsByID)

	var started []DispatchedRunInfo
	for _, task := range ready {
		owner, _ := o.Registry.GetBot(ctx, task.OwnerBotID)
		if owner == nil || !owner.Enabled {
			st := "failed"
			msg := fmt.Sprintf("Owner bot %q is unavailable", task.OwnerBotID)
			_, _ = o.Goals.UpdateTask(ctx, task.ID, UpdateGoalTaskInput{Status: &st, ResultSummary: &msg})
			continue
		}
		running := "running"
		_, _ = o.Goals.UpdateTask(ctx, task.ID, UpdateGoalTaskInput{Status: &running})
		roomTitle := roomThreadID
		if room != nil {
			roomTitle = room.Title
		}
		prompt := strings.Join([]string{
			"# Goal Task: " + task.Title,
			task.Description,
			"",
			goalBlock,
			"",
			fmt.Sprintf(`Room: "%s" (%s)`, roomTitle, roomThreadID),
			fmt.Sprintf(`When done, deliver a crisp result summary (and any file paths/URLs produced). You may also record artifacts via `+"`alma room task update %s --artifact \"label:uri\"`"+` or ask a peer in the room via `+"`alma room post \"@<slug> <question>\"`.", task.ID),
		}, "\n")
		title := owner.Name + ": " + task.Title
		if len(title) > 80 {
			title = title[:80]
		}
		model := ""
		if owner.Model != nil {
			model = *owner.Model
		}
		info, err := host.DispatchTask(ctx, DispatchGoalTaskInput{
			Title:          title,
			Task:           prompt,
			BotID:          owner.ID,
			RoomThreadID:   roomThreadID,
			GoalTaskID:     task.ID,
			SourceThreadID: roomThreadID,
			Model:          model,
		})
		if err != nil {
			st := "failed"
			msg := err.Error()
			_, _ = o.Goals.UpdateTask(ctx, task.ID, UpdateGoalTaskInput{Status: &st, ResultSummary: &msg})
			continue
		}
		if info != nil {
			var rid, rtid *string
			if info.ID != "" {
				v := info.ID
				rid = &v
			}
			if info.ThreadID != "" {
				v := info.ThreadID
				rtid = &v
			}
			_, _ = o.Goals.UpdateTask(ctx, task.ID, UpdateGoalTaskInput{RunID: rid, RunThreadID: rtid})
			started = append(started, *info)
		}
	}
	return started
}

// OnBackgroundRunFinished handles completion of a goal task's background run.
func (o *Orchestrator) OnBackgroundRunFinished(ctx context.Context, roomThreadID, goalTaskID, runID, runThreadID, status, summary, errText string) {
	if roomThreadID == "" || goalTaskID == "" {
		return
	}
	task, err := o.Goals.GetTaskByID(ctx, goalTaskID)
	if err != nil || task == nil {
		return
	}
	failed := status == "failed" || status == "skipped"
	st := "done"
	sum := strings.TrimSpace(summary)
	if failed {
		st = "failed"
		if errText != "" {
			sum = errText
		}
		if sum == "" {
			sum = "Task failed"
		}
	} else if sum == "" {
		sum = "Completed"
	}
	var ridPtr, rthPtr *string
	if runID != "" {
		ridPtr = &runID
	}
	if runThreadID != "" {
		rthPtr = &runThreadID
	}
	_, _ = o.Goals.UpdateTask(ctx, task.ID, UpdateGoalTaskInput{
		Status: &st, ResultSummary: &sum, RunID: ridPtr, RunThreadID: rthPtr,
	})

	owner, _ := o.Registry.GetBot(ctx, task.OwnerBotID)
	prefix := fmt.Sprintf(`Finished "%s":`, task.Title)
	if failed {
		prefix = fmt.Sprintf(`Task "%s" failed:`, task.Title)
	}
	var author *BotAuthorMeta
	if owner != nil {
		a := o.Registry.AuthorOf(owner)
		author = &a
	}
	if host := o.getHost(); host != nil {
		host.PostRoomMessage(ctx, roomThreadID, prefix+" "+sum, author, map[string]any{
			"type":     "report",
			"runId":    runID,
			"threadId": runThreadID,
			"status":   st,
			"title":    task.Title,
			"botId":    task.OwnerBotID,
		}, "goal-task")
	}

	// Cascade newly unblocked tasks.
	o.DispatchReadyGoalTasks(ctx, roomThreadID)

	// Check if all tasks finished → move goal to review & wake lead/reviewer.
	goal, _ := o.Goals.GetActiveGoal(ctx, roomThreadID)
	if goal != nil && goal.Status == "executing" && len(goal.Tasks) > 0 {
		allSettled := true
		for _, t := range goal.Tasks {
			if t.Status == "todo" || t.Status == "running" || t.Status == "waiting_approval" {
				allSettled = false
				break
			}
		}
		if allSettled {
			_, _ = o.Goals.SetGoalStatus(ctx, roomThreadID, "review")
			room, _ := o.GetRoom(ctx, roomThreadID)
			if room != nil && !room.Paused {
				// Everyone sees the results; reviewers look first.
				var first []string
				for _, m := range room.Members {
					if m.Role == "reviewer" && m.Enabled {
						first = append(first, m.BotID)
					}
				}
				if room.LeadBotID != nil {
					first = append(first, *room.LeadBotID)
				}
				o.wakeRoom(ctx, room, "", first)
				go o.pump(context.Background(), roomThreadID)
			}
		}
	}
}

// ── Internals ───────────────────────────────────────────────────────────

func (o *Orchestrator) floorForLocked(threadID, kind string, maxTurns int) *floorState {
	fl := o.floors[threadID]
	if fl == nil {
		fl = &floorState{kind: kind, maxTurns: maxTurns}
		o.floors[threadID] = fl
	}
	fl.maxTurns = maxTurns
	return fl
}

func enqueueLocked(fl *floorState, botID string) {
	if botID == "" || fl.speakingBotID == botID {
		return
	}
	for _, existing := range fl.queue {
		if existing == botID {
			return
		}
	}
	fl.queue = append(fl.queue, botID)
}

func (o *Orchestrator) memberProfiles(ctx context.Context, room *BotRoomSummary) []BotProfile {
	var out []BotProfile
	for _, m := range room.Members {
		if !m.Enabled {
			continue
		}
		if b, _ := o.Registry.GetBot(ctx, m.BotID); b != nil && b.Enabled {
			out = append(out, *b)
		}
	}
	return out
}

func (o *Orchestrator) recordRoomSpend(ctx context.Context, threadID string, costUsd float64) {
	db, err := o.Registry.db(ctx)
	if err != nil {
		return
	}
	_, _ = db.ExecContext(ctx, `UPDATE bot_rooms SET spent_usd = ROUND(spent_usd + ?, 4), updated_at = ? WHERE thread_id = ?`, costUsd, nowISO(), threadID)
}
