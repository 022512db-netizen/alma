package server

// G7 part 6c(b), group 1 (turnprep/body.go): the turn_prompt bodies of a
// send Go's entry took, built from the entry frame and Go's state and
// compared with the ones Node's prepare sent.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"runtime"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/settings"
	"github.com/yetone/alma/server-go/internal/threadshttp"
	"github.com/yetone/alma/server-go/internal/turnprep"
	"github.com/yetone/alma/server-go/internal/turnprompt"
	"github.com/yetone/alma/server-go/internal/turnrefs"
	"github.com/yetone/alma/server-go/internal/workspaces"
)

// enteredSendTTL bounds how long an entered send waits for its
// turn_prompt (savedUserTTL's bound).
const enteredSendTTL = 2 * time.Minute

type enteredSend struct {
	send turnprep.EnteredSend
	at   time.Time
}

// enteredSends is the last claimed send of each thread that Go's entry
// took. A claimed send that stays in Node clears its thread's: that
// send's prepare is not the entered one's.
type enteredSends struct {
	mu sync.Mutex
	m  map[string]enteredSend
}

// note is threads.Service.OnEntry.
func (e *enteredSends) note(threadID string, frame []byte, entered bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !entered {
		delete(e.m, threadID)
		return
	}
	var f struct {
		Data struct {
			Model  string          `json:"model"`
			Effort json.RawMessage `json:"reasoningEffort"`
		} `json:"data"`
	}
	if json.Unmarshal(frame, &f) != nil {
		delete(e.m, threadID)
		return
	}
	var effort any
	if len(f.Data.Effort) > 0 {
		if v, err := jsonx.Parse(f.Data.Effort); err == nil {
			effort = v
		}
	}
	if e.m == nil {
		e.m = map[string]enteredSend{}
	}
	e.m[threadID] = enteredSend{send: turnprep.EnteredSend{Model: f.Data.Model, Effort: effort}, at: time.Now()}
}

// take is the thread's entered send, read once: the send's first
// turn_prompt is its own. A later prepare of the thread (a retry attempt,
// a steer's follow-up turn, a channel or cron turn Node starts with no
// client frame) has other inputs, so it gets none.
func (e *enteredSends) take(threadID string) (turnprep.EnteredSend, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, ok := e.m[threadID]
	delete(e.m, threadID)
	if ok && time.Since(r.at) > enteredSendTTL {
		return turnprep.EnteredSend{}, false
	}
	return r.send, ok
}

// bodySections is turnprep.BodyInputs.Sections: the section routes Node's
// process has (a section without its route has no body in Node's frame);
// the history section rides whenever any section does.
func (s *Server) bodySections() map[string]bool {
	on := func(k string) bool { return s.nodeGetenv(k) != "" }
	m := map[string]bool{
		"prompt":  on(turnprompt.Env),
		"project": on(workspaces.TurnProjectEnv),
		"refs":    on(turnrefs.Env),
	}
	m["history"] = m["prompt"] || m["project"] || m["refs"] || on("ALMA_GO_TURN_SKILLS_URL") || on("ALMA_GO_TURN_GUIDE_URL") ||
		on("ALMA_GO_TURN_CHANNEL_URL")
	return m
}

// turnPromptBodies compares group 1's bodies with a tagged turn_prompt's
// and answers each that agrees from Go's (in is changed in place).
func (s *Server) turnPromptBodies(threadID string, in *jsonx.Object) {
	if id, _ := in.Val("prepareId").(string); id == "" || !turnprep.Enabled() || !turnprep.BodyPromptInGo() {
		return
	}
	e, ok := s.entered.take(threadID)
	if !ok {
		log.Printf("[GoPrepare] thread %s: body not built in Go (not a send Go entered)", threadID)
		return
	}
	s.openDB()
	db := s.DB()
	if db == nil {
		log.Printf("[GoPrepare] thread %s: body not built in Go (no database)", threadID)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	bi := turnprep.BodyInputs{ThreadID: threadID, Windows: runtime.GOOS == "windows", Sections: s.bodySections(), Activity: false}
	// The clock and the activity store are Node's process facts: borrowed.
	bi.NowMs = time.Now().UnixMilli()
	if p, ok := jsonx.AsObject(in.Val("prompt")); ok && p.Has("nowMs") {
		bi.NowMs = p.Val("nowMs")
	}
	if h, ok := jsonx.AsObject(in.Val("history")); ok {
		if h.Has("activityRecorder") {
			bi.Activity = h.Val("activityRecorder")
		}
		if e, ok := h.Val("ephemeralContext").(string); ok && e != "" {
			bi.Ephemeral = e
			log.Printf("[GoPrepare] thread %s: body borrows the ephemeral context (%d chars)", threadID, len(e))
		}
	}
	bi.Workspace = turnWorkspace(ctx, db, threadID)
	bi.CrewCatalog, bi.Headless, bi.PromptWhy = s.turnPromptFacts(ctx, db, threadID)
	res, err := threadshttp.TurnMessages(ctx, db, threadID, threadshttp.TurnHistoryInput{Ephemeral: bi.Ephemeral, HostZone: threadshttp.HostZone()})
	if err != nil {
		bi.MessagesWhy = err.Error()
	} else {
		bi.Messages = res.Prompt
	}
	bodies := turnprep.PromptBodies(e, bi)
	for _, k := range []string{"prompt", "channel", "project", "refs", "history"} {
		b := bodies[k]
		if o := turnprep.CompareBody(threadID, k, b, in.Val(k)); o.Agrees {
			in.Set(k, b.Value)
		}
	}
}

// turnPromptFacts is the prompt body's crewCatalog and headless: the
// settings' agents section and the thread's metadata.headless.
func (s *Server) turnPromptFacts(ctx context.Context, db *sql.DB, threadID string) (crew any, headless bool, why string) {
	if s.Settings == nil {
		return nil, false, "no settings service"
	}
	n, err := s.Settings.ManagedAgents(ctx)
	if err != nil {
		return nil, false, "agents settings: " + err.Error()
	}
	if crew, err = settings.CrewCatalog(n); err != nil {
		return nil, false, "crew catalog: " + err.Error()
	}
	var meta sql.NullString
	err = db.QueryRowContext(ctx, `SELECT "metadata" FROM "chat_threads" WHERE "id" = ?`, threadID).Scan(&meta)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, "no thread row"
	}
	if err != nil {
		return nil, false, "thread row: " + err.Error()
	}
	if meta.Valid && meta.String != "" {
		v, err := jsonx.Parse([]byte(meta.String))
		if err != nil {
			return nil, false, "thread metadata: bad JSON"
		}
		if o, ok := jsonx.AsObject(v); ok {
			headless = o.Val("headless") == true
		}
	}
	return crew, headless, ""
}
