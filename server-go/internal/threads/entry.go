package threads

// G7 4.3 step 1 (PLAN.md "G7", 4.3 plan): the turn entry's claim. A
// claimed generate_response that none of the fallbacks below sends back to
// Node is one Go may enter itself. Steps 2–4 (the user row and the
// registry from Go's entry, turn_run from Go's own build, Node's side
// without a BridgedTurn) are not built, so even a turn Go would take is
// still forwarded: this step decides and logs, and the wide set counts the
// decisions per reason before anything acts on them.
//
// Off by default: ALMA_GO_TURN_ENTRY_CLAIM=1 turns the decision on, and the
// G6 kill switches (TurnEntryInGo: ALMA_NODE_GEN_TURN_ENTRY, OWNER,
// REGISTRY) keep it off whatever that says.
//
// The fallbacks the frame shows (each logged `[GoTurn] entry stays in Node
// (<why>)`); the ones only a build shows (QuickChat's tail, compaction
// past the token limit, history with the activity recorder: turnprep's
// `not built in Go` reasons) are step 3's, checked after Go's build.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/genreg"
)

// EntryClaimEnabled: the claim decision runs (4.3 step 1; off by default).
func EntryClaimEnabled() bool {
	return os.Getenv("ALMA_GO_TURN_ENTRY_CLAIM") == "1" && TurnEntryInGo()
}

type entryFrame struct {
	Type string `json:"type"`
	Data struct {
		ThreadID           string          `json:"threadId"`
		Model              string          `json:"model"`
		UserMessage        json.RawMessage `json:"userMessage"`
		RetryOfMessageID   json.RawMessage `json:"retryOfMessageId"`
		ReplaceMessageID   json.RawMessage `json:"replaceMessageId"`
		Regenerate         json.RawMessage `json:"regenerate"`
		Source             json.RawMessage `json:"source"`
		ToolKeys           []string        `json:"toolKeys"`
		FromQuickChat      json.RawMessage `json:"fromQuickChat"`
		HummingbirdContext json.RawMessage `json:"hummingbirdContext"`
		NoTools            json.RawMessage `json:"noTools"`
		EphemeralModel     json.RawMessage `json:"ephemeralModel"`
		EphemeralContext   json.RawMessage `json:"ephemeralContext"`
	} `json:"data"`
}

// entryInputs is what the decision reads besides the frame: the claim's
// decision, the plugin gate's answer (nil: none), whether Node holds the
// thread's stops (G6a), and the model's provider row type ("" with found
// false: no row).
type entryInputs struct {
	decision string
	plugins  *bool
	held     bool
	provider func(id string) (typ string, found bool, err error)
}

// entryFallback is why a claimed send stays in Node; "" = Go may enter it.
func entryFallback(msg []byte, in entryInputs) string {
	var f entryFrame
	if json.Unmarshal(msg, &f) != nil || f.Type != "generate_response" || f.Data.ThreadID == "" {
		return "not a generate_response"
	}
	d := f.Data
	switch {
	case truthy(d.RetryOfMessageID) || truthy(d.ReplaceMessageID) || string(d.Regenerate) == "true":
		return "retry fold"
	case in.decision == genreg.DecisionFold:
		return "steer" // 4.3 step 5
	case in.decision != genreg.DecisionTurn:
		return "decision " + in.decision
	case !truthy(d.UserMessage):
		return "no user message"
	case truthy(d.Source):
		return "source"
	case truthy(d.FromQuickChat) || truthy(d.HummingbirdContext):
		return "QuickChat"
	case len(d.ToolKeys) > 0 && !contains(d.ToolKeys, "__auto__"):
		return "tools picked by hand"
	case truthy(d.NoTools) || truthy(d.EphemeralModel) || truthy(d.EphemeralContext):
		return "ephemeral turn"
	case d.Model == "":
		return "no model"
	case in.plugins == nil:
		return "no plugin gate"
	case *in.plugins:
		return "plugins may take part"
	case in.held:
		return "Node-held thread"
	}
	providerID, _, ok := strings.Cut(d.Model, ":")
	if !ok || providerID == "" {
		return "no provider in model"
	}
	if in.provider == nil {
		return "no provider row"
	}
	typ, found, err := in.provider(providerID)
	switch {
	case err != nil:
		return "provider row unread"
	case !found:
		return "no provider row"
	case typ == "acp":
		return "ACP provider"
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// logEntryClaim logs the claim decision for a forwarded send (4.3 step 1);
// nothing else changes: the frame goes to Node either way.
func (s *Service) logEntryClaim(msg []byte, cl claimRef, plugins *bool) {
	if cl.ID == "" || s.ctl == nil || !EntryClaimEnabled() {
		return
	}
	in := entryInputs{decision: cl.Decision, plugins: plugins}
	s.holdMu.Lock()
	in.held = !s.holdsKnown || s.holds[cl.ThreadID]
	s.holdMu.Unlock()
	if s.ctl.DB != nil {
		if db := s.ctl.DB(); db != nil {
			in.provider = func(id string) (string, bool, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				var typ string
				err := db.QueryRowContext(ctx, `SELECT type FROM providers WHERE id = ?`, id).Scan(&typ)
				if errors.Is(err, sql.ErrNoRows) {
					return "", false, nil
				}
				return typ, err == nil, err
			}
		}
	}
	if why := entryFallback(msg, in); why != "" {
		log.Printf("[GoTurn] send %s on thread %s: entry stays in Node (%s)", cl.ID, cl.ThreadID, why)
		return
	}
	log.Printf("[GoTurn] send %s on thread %s: entry would be Go's (forwarded: steps 2-4 not built)", cl.ID, cl.ThreadID)
}
