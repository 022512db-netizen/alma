package server

// G27 slice 2: turnSettingsInheritance.ts for the idle driver. A turn the
// server starts itself (a goal's, a steering follow-up's, …) carries no tool
// selection; generateChatResponse gives it the thread's last interactive
// turn's (captureInteractiveTurnSettings / inheritTurnSettings), or after a
// restart the thread's saved selection (interactiveTurnSettingsFor), so its
// request sends the same tool list and keeps the prompt cache. Node keeps
// the last interactive turn's settings in its process; while Node is idle
// the interactive turns are Go's, so Go keeps them (a Node that starts
// later has none of them, as after a restart: the saved selection).

import (
	"context"
	"database/sql"
	"sync"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turnprep"
)

// settingsInheritingSources is SETTINGS_INHERITING_SOURCES.
var settingsInheritingSources = map[string]bool{
	"background-resume": true, "steering-followup": true, "loop": true,
	"goal": true, "recovery": true, "personal-followup": true,
}

// turnSettings is InheritableTurnSettings (fast: fastMode, G410).
type turnSettings struct {
	toolKeys, mcp, effort, fast any
}

// interactiveSettings is Node's lastInteractiveTurnSettings for the turns
// the idle driver ran.
type interactiveSettings struct {
	mu sync.Mutex
	m  map[string]turnSettings
}

func (i *interactiveSettings) set(threadID string, t turnSettings) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.m == nil {
		i.m = map[string]turnSettings{}
	}
	i.m[threadID] = t
}

func (i *interactiveSettings) get(threadID string) (turnSettings, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	t, ok := i.m[threadID]
	return t, ok
}

// inheritSettings is generateChatResponse's capture-or-inherit on the
// entered send e (after the WS handler's pickerless read): a send that
// names its tools and is not one the server started is remembered; a
// server-started one fills what it left unset from the remembered or the
// saved selection. why != "": the saved selection cannot be read as Node
// reads it.
func (s *Server) inheritSettings(ctx context.Context, db *sql.DB, threadID string, e *turnprep.EnteredSend) (inherited bool, why string) {
	src := e.Source()
	if !settingsInheritingSources[src] {
		// captureInteractiveTurnSettings: Array.isArray(opts.toolKeys).
		if _, ok := e.ToolKeys.([]any); ok {
			s.interactive.set(threadID, turnSettings{toolKeys: jsonx.DeepClone(e.ToolKeys), mcp: jsonx.DeepClone(e.EnabledMCP), effort: e.Effort, fast: turnprep.FastChoice(e.FastMode)})
		}
		return false, ""
	}
	fb, ok := s.interactive.get(threadID)
	if !ok {
		// interactiveTurnSettingsFor after a restart: the saved selection.
		saved, found, why := savedTurnSettings(ctx, db, threadID)
		if why != "" || !found {
			return false, why
		}
		fb = saved
	}
	// inheritTurnSettings: only what the turn left undefined.
	if e.ToolKeys == nil {
		e.ToolKeys = jsonx.DeepClone(fb.toolKeys)
	}
	if e.EnabledMCP == nil {
		e.EnabledMCP = jsonx.DeepClone(fb.mcp)
	}
	if e.Effort == nil {
		e.Effort = fb.effort
	}
	if turnprep.FastChoice(e.FastMode) == nil {
		e.FastMode = fb.fast
	}
	return true, ""
}

// savedTurnSettings is interactiveTurnSettingsFor's after-restart half: the
// thread's saved tool selection (AUTO or an array) as toolKeys; found =
// false: null. why != "": the row cannot be read as Node reads it.
func savedTurnSettings(ctx context.Context, db *sql.DB, threadID string) (t turnSettings, found bool, why string) {
	var raw sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT "tools" FROM "chat_threads" WHERE "id" = ?`, threadID).Scan(&raw); err != nil && err != sql.ErrNoRows {
		return t, false, "thread tools: " + err.Error()
	}
	if !raw.Valid || raw.String == "" {
		return t, false, ""
	}
	v, err := jsonx.Parse([]byte(raw.String))
	if err != nil {
		return t, false, "thread tools: bad JSON"
	}
	switch k := v.(type) {
	case string:
		if k != turnprep.AutoTools {
			return t, false, ""
		}
		t.toolKeys = []any{turnprep.AutoTools}
	case []any:
		t.toolKeys = k
	default:
		return t, false, ""
	}
	return t, true, ""
}

// interactiveTurnSettingsFor is Node's: the remembered settings, else the
// saved selection.
func (s *Server) interactiveTurnSettingsFor(ctx context.Context, db *sql.DB, threadID string) (turnSettings, bool, string) {
	if t, ok := s.interactive.get(threadID); ok {
		return t, true, ""
	}
	return savedTurnSettings(ctx, db, threadID)
}
