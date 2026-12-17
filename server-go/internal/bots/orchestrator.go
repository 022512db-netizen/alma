package bots

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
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
	Mode                string              `json:"mode"` // manual | lead | roundtable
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
}

var (
	validRoomModes = map[string]bool{"manual": true, "lead": true, "roundtable": true}
	// roomRouterTimeout bounds the roundtable speaker-picker model call so a
	// slow router falls back to the lead bot instead of cancelling pump().
	roomRouterTimeout = 8 * time.Second
	roomPumpTimeout   = 15 * time.Second
	validRoles        = map[string]bool{"lead": true, "member": true, "reviewer": true}
	jsonObjRE         = regexp.MustCompile(`\{[\s\S]*\}`)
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

// RouterDecision is the parsed output of the roundtable speaker selector.
type RouterDecision struct {
	NextBotID string
	Action    string // speak | wait_user | done
	Reason    string
}

// ParseRouterDecision parses the lightweight JSON response from the speaker router.
func ParseRouterDecision(raw string, members []BotProfile) *RouterDecision {
	m := jsonObjRE.FindString(strings.TrimSpace(raw))
	if m == "" {
		return nil
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(m), &parsed) != nil {
		return nil
	}
	nextStr, _ := parsed["next"].(string)
	if nextStr == "" {
		nextStr, _ = parsed["nextBotId"].(string)
	}
	nextStr = strings.TrimSpace(nextStr)
	reason, _ := parsed["reason"].(string)
	reason = strings.TrimSpace(reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	upper := strings.ToUpper(nextStr)
	if nextStr == "" || upper == "WAIT_USER" {
		return &RouterDecision{Action: "wait_user", Reason: reason}
	}
	if upper == "DONE" || upper == "NONE" {
		return &RouterDecision{Action: "done", Reason: reason}
	}
	cleaned := strings.ToLower(strings.TrimLeft(nextStr, "@"))
	for _, b := range members {
		if !b.Enabled {
			continue
		}
		if strings.ToLower(b.ID) == cleaned || strings.ToLower(b.Slug) == cleaned || strings.ToLower(b.Name) == cleaned {
			return &RouterDecision{NextBotID: b.ID, Action: "speak", Reason: reason}
		}
	}
	return nil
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
		r.Mode = "lead"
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

	mrows, err := db.QueryContext(ctx, `SELECT bot_id, role, joined_at FROM bot_room_members WHERE room_thread_id = ? ORDER BY joined_at ASC`, threadID)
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
	if title == "" {
		title = "Bot Room"
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 600 {
		desc = desc[:600]
	}
	mode := in.Mode
	if !validRoomModes[mode] {
		mode = "lead"
	}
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

	var leadBot *BotProfile
	if in.LeadBotID != "" {
		if lb, _ := o.Registry.GetBot(ctx, in.LeadBotID); lb != nil {
			leadBot = lb
		}
	}
	if leadBot == nil {
		for i := range resolved {
			if resolved[i].IsDefault {
				leadBot = &resolved[i]
				break
			}
		}
	}
	if leadBot == nil && len(resolved) > 0 {
		leadBot = &resolved[0]
	}
	if leadBot != nil && !seen[leadBot.ID] {
		seen[leadBot.ID] = true
		resolved = append([]BotProfile{*leadBot}, resolved...)
	}
	reviewers := map[string]bool{}
	for _, ref := range in.ReviewerBotIDs {
		if rb, _ := o.Registry.GetBot(ctx, ref); rb != nil {
			reviewers[rb.ID] = true
		}
	}

	model := host.DefaultModel(ctx)
	if leadBot != nil && leadBot.Model != nil && *leadBot.Model != "" {
		model = *leadBot.Model
	}
	wsID := in.WorkspaceID
	if wsID == "" && leadBot != nil && leadBot.WorkspaceID != nil {
		wsID = *leadBot.WorkspaceID
	}
	threadID, err := host.CreateRoomThread(ctx, title, model, wsID)
	if err != nil {
		return nil, err
	}

	now := nowISO()
	var leadVal any
	if leadBot != nil {
		leadVal = leadBot.ID
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO bot_rooms (
			thread_id, title, description, mode, lead_bot_id, max_consecutive_turns,
			budget_usd, spent_usd, paused, pause_reason, active_goal_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, NULL, NULL, ?, ?)`,
		threadID, title, desc, mode, leadVal, maxTurns, budgetVal, now, now,
	)
	if err != nil {
		return nil, err
	}
	for _, b := range resolved {
		role := "member"
		if leadBot != nil && b.ID == leadBot.ID {
			role = "lead"
		} else if reviewers[b.ID] {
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
	if in.ClearLead {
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

// ResumeRoom unpauses a room, resets turn counters, and triggers the next speaker.
func (o *Orchestrator) ResumeRoom(ctx context.Context, threadID, nextBotID string) (*BotRoomSummary, error) {
	p := false
	room, err := o.UpdateRoom(ctx, threadID, UpdateRoomInput{Paused: &p, ClearPauseReason: true})
	if err != nil {
		return nil, err
	}
	members := o.memberProfiles(ctx, room)
	o.mu.Lock()
	fl := o.floorForLocked(threadID, "room", room.MaxConsecutiveTurns)
	fl.consecutiveBotTurns = 0
	fl.consecutivePasses = 0
	lastSpeaker := fl.speakingBotID
	o.mu.Unlock()

	var chosen string
	if nextBotID != "" {
		if b, _ := o.Registry.GetBot(ctx, nextBotID); b != nil {
			for _, m := range room.Members {
				if m.BotID == b.ID && m.Enabled {
					chosen = b.ID
					break
				}
			}
		}
	}
	if chosen == "" {
		dec := o.pickNextSpeaker(ctx, room, members, lastSpeaker)
		if dec.Action == "speak" && dec.NextBotID != "" {
			chosen = dec.NextBotID
		} else if room.LeadBotID != nil {
			chosen = *room.LeadBotID
		} else if len(members) > 0 {
			chosen = members[0].ID
		}
	}
	if chosen != "" {
		o.mu.Lock()
		enqueueLocked(fl, chosen)
		o.mu.Unlock()
		go o.pump(context.Background(), threadID)
	}
	return o.GetRoom(ctx, threadID)
}

// ── Floor Scheduling ────────────────────────────────────────────────────

// OnUserMessage handles a human message posted in a Bot Room: preempts running
// bot turns, unpauses, resets counters, and queues the appropriate bot(s).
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
	if h := o.getHost(); h != nil && h.IsGenerating(threadID) {
		h.StopGeneration(threadID)
	}

	o.mu.Lock()
	fl := o.floorForLocked(threadID, "room", room.MaxConsecutiveTurns)
	fl.queue = nil
	fl.consecutiveBotTurns = 0
	fl.consecutivePasses = 0
	o.mu.Unlock()

	mentioned := ExtractMentionedBots(text, members, "", 3, false)
	if len(mentioned) > 0 {
		o.mu.Lock()
		for _, b := range mentioned {
			enqueueLocked(fl, b.ID)
		}
		o.mu.Unlock()
	} else if room.Mode == "manual" {
		o.emitRoomChanged(ctx, threadID)
		if h := o.getHost(); h != nil && !h.IsGenerating(threadID) {
			o.clearRoomGenerating(ctx, h, threadID, "")
		}
		return nil
	} else if room.Mode == "lead" {
		leadID := members[0].ID
		if room.LeadBotID != nil {
			for _, b := range members {
				if b.ID == *room.LeadBotID {
					leadID = b.ID
					break
				}
			}
		}
		o.mu.Lock()
		enqueueLocked(fl, leadID)
		o.mu.Unlock()
	} else {
		dec := o.pickNextSpeaker(ctx, room, members, "")
		pick := members[0].ID
		if dec.Action == "speak" && dec.NextBotID != "" {
			pick = dec.NextBotID
		} else if room.LeadBotID != nil {
			for _, b := range members {
				if b.ID == *room.LeadBotID {
					pick = b.ID
					break
				}
			}
		}
		o.mu.Lock()
		enqueueLocked(fl, pick)
		o.mu.Unlock()
	}
	// Decouple pump from ctx so a slow roundtable pickNextSpeaker call cannot
	// hand an already-expired deadline into GetRoom / StartBotTurn (Discord: Lifesign).
	pumpCtx, pumpCancel := context.WithTimeout(context.WithoutCancel(ctx), roomPumpTimeout)
	defer pumpCancel()
	o.emitRoomChanged(pumpCtx, threadID)
	o.pump(pumpCtx, threadID)
	return nil
}

// OnBotPost posts an attributed update from a bot into a Room and wakes @mentioned peers.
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
		mentioned := ExtractMentionedBots(clean, members, bot.ID, 2, false)
		if len(mentioned) > 0 {
			o.mu.Lock()
			fl := o.floorForLocked(roomThreadID, "room", room.MaxConsecutiveTurns)
			shouldPump := fl.consecutiveBotTurns < room.MaxConsecutiveTurns
			if shouldPump {
				for _, b := range mentioned {
					enqueueLocked(fl, b.ID)
				}
			}
			o.mu.Unlock()
			if shouldPump {
				go o.pump(context.Background(), roomThreadID)
			}
		}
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
		if fl := o.floors[threadID]; fl != nil {
			fl.speakingBotID = ""
			fl.pumping = false
			if typ == "generation_stopped" {
				fl.queue = nil
			}
		}
		o.mu.Unlock()
		if isRoom {
			o.emitRoomChanged(ctx, threadID)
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
	spokeBotID := ""
	if fl != nil {
		spokeBotID = fl.speakingBotID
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
	if personal.IsQuietRunReply(text) {
		if msgID != "" {
			host.HideMessage(ctx, msgID, "pass")
		}
		o.mu.Lock()
		hasMore := false
		if fl != nil {
			fl.consecutivePasses++
			if fl.consecutivePasses >= 2 {
				fl.queue = nil
			} else {
				hasMore = len(fl.queue) > 0
			}
		}
		o.mu.Unlock()
		if hasMore {
			o.pump(ctx, threadID)
		} else if room != nil {
			o.emitRoomChanged(ctx, threadID)
		}
		return
	}
	if msgID != "" {
		if dup := host.RepeatOf(ctx, threadID, msgID); dup != "" {
			host.HideMessage(ctx, msgID, dup)
			o.mu.Lock()
			if fl != nil {
				fl.queue = nil
			}
			o.mu.Unlock()
			if room != nil {
				o.emitRoomChanged(ctx, threadID)
			}
			return
		}
	}
	if fl == nil {
		return
	}

	o.mu.Lock()
	fl.consecutivePasses = 0
	fl.consecutiveBotTurns++
	turns := fl.consecutiveBotTurns
	kind := fl.kind
	maxTeam := fl.maxTurns
	o.mu.Unlock()

	if kind == "team" {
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
		return
	}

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
	if turns >= fresh.MaxConsecutiveTurns {
		p := true
		reason := fmt.Sprintf("Reached %d consecutive bot turns", fresh.MaxConsecutiveTurns)
		_, _ = o.UpdateRoom(ctx, threadID, UpdateRoomInput{Paused: &p, PauseReason: &reason})
		host.PostRoomMessage(ctx, threadID,
			fmt.Sprintf("Paused after %d consecutive bot turns so you can review, steer, or click Resume.", fresh.MaxConsecutiveTurns),
			nil, map[string]any{"type": "message", "status": "waiting", "title": "Turn limit"}, "room-system",
		)
		return
	}

	members := o.memberProfiles(ctx, fresh)
	if text != "" {
		mentioned := ExtractMentionedBots(text, members, spokeBotID, 3, false)
		o.mu.Lock()
		for _, b := range mentioned {
			enqueueLocked(fl, b.ID)
		}
		o.mu.Unlock()
	}
	o.mu.Lock()
	empty := len(fl.queue) == 0
	o.mu.Unlock()
	if empty && fresh.Mode != "manual" {
		dec := o.pickNextSpeaker(ctx, fresh, members, spokeBotID)
		if dec.Action == "speak" && dec.NextBotID != "" && dec.NextBotID != spokeBotID {
			o.mu.Lock()
			enqueueLocked(fl, dec.NextBotID)
			o.mu.Unlock()
		}
	}
	o.DispatchReadyGoalTasks(ctx, threadID)
	o.emitRoomChanged(ctx, threadID)

	o.mu.Lock()
	hasNext := len(fl.queue) > 0
	o.mu.Unlock()
	if hasNext {
		o.pump(ctx, threadID)
	}
}

func (o *Orchestrator) pump(ctx context.Context, threadID string) {
	host := o.getHost()
	if host == nil {
		return
	}
	o.mu.Lock()
	fl := o.floors[threadID]
	if fl == nil || fl.pumping || len(fl.queue) == 0 {
		o.mu.Unlock()
		return
	}
	if host.IsGenerating(threadID) {
		o.mu.Unlock()
		return
	}
	kind := fl.kind
	teamCtx := fl.teamContext
	o.mu.Unlock()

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
		if len(fl.queue) == 0 {
			o.mu.Unlock()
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
		if o.Registry.IsOverBudget(bot) {
			if room != nil && bot.DailyBudgetUsd != nil {
				host.PostRoomMessage(ctx, threadID,
					fmt.Sprintf("%s skipped (daily budget $%.2f reached).", bot.Name, *bot.DailyBudgetUsd),
					nil, map[string]any{"type": "message", "status": "skipped", "title": bot.Name, "botId": bot.ID}, "room-system",
				)
			}
			continue
		}
		model := ""
		if bot.Model != nil && *bot.Model != "" {
			model = *bot.Model
		}
		if model == "" {
			model = host.ThreadModel(ctx, threadID)
		}
		if model == "" {
			model = host.DefaultModel(ctx)
		}
		if model == "" {
			log.Printf("[Room] skipping %s in %s: no model configured", bot.Slug, threadID)
			lastErr = "No model configured for this room or bot. Select a model or set a default model in Settings."
			continue
		}

		o.mu.Lock()
		fl.pumping = true
		fl.speakingBotID = bot.ID
		o.mu.Unlock()
		if room != nil {
			o.emitRoomChanged(ctx, threadID)
		}

		eph := teamCtx
		if kind == "room" && room != nil {
			eph = o.buildRoomPromptContext(ctx, room, bot)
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
			o.mu.Lock()
			fl.pumping = false
			fl.speakingBotID = ""
			o.mu.Unlock()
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
				wakeID := ""
				for _, m := range room.Members {
					if m.Role == "reviewer" && m.Enabled {
						wakeID = m.BotID
						break
					}
				}
				if wakeID == "" && room.LeadBotID != nil {
					wakeID = *room.LeadBotID
				}
				if wakeID != "" {
					o.mu.Lock()
					fl := o.floorForLocked(roomThreadID, "room", room.MaxConsecutiveTurns)
					enqueueLocked(fl, wakeID)
					o.mu.Unlock()
					go o.pump(context.Background(), roomThreadID)
				}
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

func (o *Orchestrator) pickNextSpeaker(ctx context.Context, room *BotRoomSummary, members []BotProfile, lastSpeakerID string) RouterDecision {
	host := o.getHost()
	if host == nil || len(members) == 0 {
		return RouterDecision{Action: "wait_user"}
	}
	if len(members) == 1 {
		if lastSpeakerID == members[0].ID {
			return RouterDecision{Action: "wait_user"}
		}
		return RouterDecision{NextBotID: members[0].ID, Action: "speak"}
	}
	var rosterLines []string
	for _, b := range members {
		role := "member"
		for _, m := range room.Members {
			if m.BotID == b.ID {
				role = m.Role
				break
			}
		}
		rosterLines = append(rosterLines, fmt.Sprintf("- @%s (%s, role=%s): %s", b.Slug, b.Name, role, b.Description))
	}
	transcript := host.RecentTranscript(ctx, room.ThreadID, 12)
	system := `You are the floor moderator for a multi-bot collaboration room. Pick the SINGLE best next bot to speak, or WAIT_USER if the user needs to decide/answer, or DONE if the bots reached a clear conclusion. Output ONLY JSON: {"next":"@slug|WAIT_USER|DONE","reason":"short reason"}. Never pick the bot that just spoke unless nobody else fits.`
	prompt := fmt.Sprintf("Room: %s (mode=%s)\nMembers:\n%s\nLast speaker: %s\n\nRecent transcript:\n%s",
		room.Title, room.Mode, strings.Join(rosterLines, "\n"), lastSpeakerID, transcript)
	routerCtx, cancel := context.WithTimeout(ctx, roomRouterTimeout)
	defer cancel()
	raw := host.SmallText(routerCtx, system, prompt, "")
	if dec := ParseRouterDecision(raw, members); dec != nil {
		return *dec
	}
	return RouterDecision{Action: "wait_user", Reason: "default_wait"}
}

func (o *Orchestrator) buildRoomPromptContext(ctx context.Context, room *BotRoomSummary, bot *BotProfile) string {
	var members []string
	role := "member"
	for _, m := range room.Members {
		if m.BotID == bot.ID {
			role = m.Role
		}
		members = append(members, fmt.Sprintf("- %s (@%s, %s): %s", m.Name, m.Slug, m.Role, m.Description))
	}
	allBots, _ := o.Registry.ListBots(ctx, true)
	byID := make(map[string]BotProfile, len(allBots))
	for _, b := range allBots {
		byID[b.ID] = b
	}
	goalBlock := o.Goals.FormatPromptBlock(ctx, room.ThreadID, byID)
	lines := []string{
		fmt.Sprintf(`<bot_room threadId="%s" mode="%s" role="%s">`, room.ThreadID, room.Mode, role),
		fmt.Sprintf("You are %s (@%s) participating in collaborative Bot Room %q.", bot.Name, bot.Slug, room.Title),
		"Room members:",
		strings.Join(members, "\n"),
		"",
		"Collaboration rules:",
		"- Messages from other bots appear as `[Name (@slug)]: ...` and the human user appears as `[Owner (User)]: ...`. Stay strictly in your own identity and specialty.",
		"- Keep messages concise and actionable. Only @mention 1-2 peer bots when you need their input next; never @mention yourself.",
		`- If you have nothing genuinely new or dissenting to add, reply strictly "(no output)".`,
		"- For multi-step execution, use the Goal Blackboard (`alma room goal set`, `alma room task add`, `alma room goal start`, `alma room decision add`).",
		"- If a decision requires the user, run `alma room pause \"<question>\"`.",
		fmt.Sprintf("- Turn cap: %d consecutive bot turns.", room.MaxConsecutiveTurns),
	}
	if goalBlock != "" {
		lines = append(lines, "", goalBlock)
	}
	lines = append(lines, "</bot_room>")
	return strings.Join(lines, "\n")
}
