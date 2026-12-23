package server

// G212: the activity recorder's part of a turn's dynamic context in Go.
// prepareTurnRequest's Activity Recorder injection (electron/server.ts)
// appends to dynamicContext, from the last user message of the converted
// history: for a bare greeting the recent-activity digest and its hint
// (activity.ComputeTurnContext, B-turnactivity), for a substantive message
// (4+ UTF-16 units) the past activity the local embedding model finds
// relevant. Go builds the part itself so the turn contexts (and with them
// the history conversion) can be Go's while the recorder is on:
//
//   - the last user message is converted as Go's runner converts it
//     (turns.ConvertHistory), and read as buildTurnActivity reads it;
//   - the relevance search is the local embedding model's, which runs in
//     Node: Go asks Node's embedder (activity/control op "relevant"), which
//     answers null while its model is not loaded, as Node's own check does.
//     A Node that is not up has no model loaded: no search;
//   - anything Go cannot read as Node would (a lone surrogate, a fallback of
//     the conversion or of the context, a bridge that fails) leaves the part
//     and the turn contexts to Node.
//
// Kill switch ALMA_NODE_TURN_ACTIVITY_PART=1: the part (and the contexts)
// stay Node's whenever the recorder is on.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/turns"
)

const activityPartKill = "ALMA_NODE_TURN_ACTIVITY_PART"

// activityLastUser is buildTurnActivity's lastUserContent over the history
// Go converts: the last user message's content as the wire carries it
// (null without one). why: Go cannot read it as Node does.
func activityLastUser(msgs []any) (json.RawMessage, string) {
	var last *jsonx.Object
	for i := len(msgs) - 1; i >= 0; i-- {
		o, ok := jsonx.AsObject(msgs[i])
		if !ok {
			return nil, "a message that is not an object"
		}
		if o.Val("role") == "user" && o.Val("parts") != nil {
			last = o
			break
		}
	}
	if last == nil {
		return json.RawMessage("null"), ""
	}
	raw := jsonx.Marshal(last)
	if !utf8.Valid(raw) {
		return nil, "a lone surrogate"
	}
	out, err := turns.ConvertHistory(&turns.TurnHistoryRequest{Messages: []json.RawMessage{raw}})
	if err != nil {
		return nil, err.Error()
	}
	for i := len(out) - 1; i >= 0; i-- {
		m := out[i]
		if m.Role != "user" {
			continue
		}
		if !m.HasParts() {
			b, _ := json.Marshal(m.Content)
			return b, ""
		}
		parts := make([]activity.TurnPart, len(m.Parts))
		for j, p := range m.Parts {
			typ := p.Type
			parts[j].Type = &typ
			if p.Type == "text" {
				text := p.Text
				parts[j].Text = &text
			}
		}
		b, _ := json.Marshal(parts)
		return b, ""
	}
	return json.RawMessage("null"), ""
}

func u16len(s string) int { return len(utf16.Encode([]rune(s))) }

// turnActivityPart is the text prepareTurnRequest appends to dynamicContext
// with the recorder on, or why Go leaves it to Node.
func (s *Server) turnActivityPart(ctx context.Context, db *sql.DB, msgs []any) (string, string) {
	if os.Getenv(activityPartKill) == "1" {
		return "", "kill switch " + activityPartKill
	}
	lastUser, why := activityLastUser(msgs)
	if why != "" {
		return "", why
	}
	now := time.Now
	if s.activityNow != nil {
		now = s.activityNow
	}
	tc, err := activity.ComputeTurnContext(db, now(), &activity.TurnContextRequest{LastUser: lastUser})
	if err != nil {
		return "", "turnactivity: left to Node"
	}
	if tc.Greeting {
		if tc.Digest != nil && *tc.Digest != "" && tc.Hint != nil {
			return "\n\n" + *tc.Digest + "\n\n" + *tc.Hint, ""
		}
		return "", ""
	}
	if u16len(tc.UserInput) < 4 {
		return "", ""
	}
	rel, err := s.activityRelevant(ctx, db, tc.UserInput)
	if err != nil {
		return "", "relevance: " + err.Error()
	}
	if rel == "" {
		return "", ""
	}
	return "\n\n" + rel, ""
}

var errActivityRelevant = errors.New("bad answer")

// activityRelevant is the past activity relevant to input ("" none): Go's
// search when Go has the multilingual model loaded (G264), else Node's
// embedder's (its model not loaded: none). A Node that is not up has no
// model loaded.
func (s *Server) activityRelevant(ctx context.Context, db *sql.DB, input string) (string, error) {
	if rel, ok := s.goRelevant(ctx, db, input); ok {
		return rel, nil
	}
	return s.nodeRelevant(ctx, input, nil)
}

// relevantTimeout is withTimeout(getRelevantActivityContext(...), 350).
var relevantTimeout = 350 * time.Millisecond

// goRelevant is prepareTurnRequest's relevance search in Go, run only while
// Go has the model loaded (isModelLoaded: a turn never waits on a load),
// cut off at 350ms: the search stops there too, as nobody is left to read
// what it finds (postmortem/417). A Node that is up keeps the answer for the turn's own
// prepareTurnRequest (G243's handoff), so both build the same context.
// ok false: Node's (a row this port leaves to it).
func (s *Server) goRelevant(ctx context.Context, db *sql.DB, input string) (string, bool) {
	if db == nil || !s.localEmbed.Loaded(activity.EmbedModel) {
		return "", false
	}
	now := time.Now
	if s.activityNow != nil {
		now = s.activityNow
	}
	type answer struct {
		rel string
		err error
	}
	done := make(chan answer, 1)
	search, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	go func() {
		rel, err := activity.RelevantContext(search, db, now(), input, func(ctx context.Context, text string) ([]float32, error) {
			return s.localEmbed.Embed(ctx, activity.EmbedModel, text)
		})
		done <- answer{rel, err}
	}()
	rel := ""
	select {
	case a := <-done:
		if errors.Is(a.err, httpx.ErrDefer) {
			return "", false
		}
		if a.err != nil {
			log.Printf("[ActivityContext] relevance failed: %v", a.err)
		}
		rel = a.rel
		if a.err != nil {
			rel = ""
		}
	case <-time.After(relevantTimeout):
		log.Printf("[ActivityContext] relevance: nothing after %v, the turn goes on without it", relevantTimeout)
	case <-ctx.Done():
	}
	if _, err := s.nodeRelevant(ctx, input, &rel); err != nil {
		log.Printf("[ActivityContext] relevance handoff: %v", err)
	}
	return rel, true
}

// nodeRelevant is op 'relevant': Node's search, or with answer, Go's kept
// for the turn's prepareTurnRequest. Nothing when Node is not up.
func (s *Server) nodeRelevant(ctx context.Context, input string, answer *string) (string, error) {
	if s.Child == nil || s.nodeIdle() || s.Bridge == nil {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req := jsonx.NewObject()
	req.Set("op", "relevant")
	req.Set("userInput", input)
	if answer != nil {
		if *answer == "" {
			req.Set("answer", nil)
		} else {
			req.Set("answer", *answer)
		}
	}
	o, err := s.Bridge.ActivityControl(ctx, req)
	if err != nil {
		return "", err
	}
	if e, ok := o.Val("error").(string); ok {
		return "", errors.New(e)
	}
	switch v := o.Val("relevant").(type) {
	case string:
		return v, nil
	case nil:
		if _, has := o.Get("relevant"); has {
			return "", nil
		}
	}
	return "", errActivityRelevant
}
