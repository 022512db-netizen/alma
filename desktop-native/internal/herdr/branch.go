package herdr

// Branching a herdr chat into a new tab at a message boundary (POST /api/herdr/branch).

import (
	"context"
	"errors"
	"fmt"
)

// ErrBranchOld is returned when the host's Alma does not have /api/herdr/branch yet.
var ErrBranchOld = errors.New("Update Alma on that computer to branch a chat.")

// BranchableAgent reports whether agent supports branching its session into a new tab.
func BranchableAgent(agent string) bool {
	switch agent {
	case "claude", "codex", "pi", "omp":
		return true
	}
	return false
}

// BranchResult is what POST /api/herdr/branch answers on success.
type BranchResult struct {
	PaneID    string
	SessionID string
	Text      string // For mode=="before", the user message's text for the new composer.
}

// BranchError is a host's branch refusal: its code and human sentence.
type BranchError struct{ Code, Msg string }

func (e *BranchError) Error() string { return e.Msg }

// BranchErrorMessage turns a server error code into a clear user sentence.
func BranchErrorMessage(code, detail string) string {
	switch code {
	case "pane_not_found":
		return "This chat's agent isn't running any more."
	case "message_not_found":
		return "That message isn't in the chat any more."
	case "unsupported_agent":
		if detail != "" {
			return detail
		}
		return "This agent can't be branched yet."
	case "unsupported":
		if detail != "" {
			return detail
		}
		return "This chat can't be branched."
	case "herdr_unavailable":
		return "Herdr isn't running on that computer."
	}
	if detail != "" {
		return detail
	}
	return "Couldn't create the branch."
}

// Branch forks paneID's session at messageID into a new tab. mode is "after"
// (keep turns through messageID) or "before" (cut before user messageID).
func (b *ChatBackend) Branch(ctx context.Context, paneID, messageID, mode string) (BranchResult, error) {
	if mode == "" {
		mode = "after"
	}
	r, err := b.Post(ctx, "/api/herdr/branch", map[string]string{
		"pane_id":    paneID,
		"message_id": messageID,
		"mode":       mode,
	})
	if err != nil {
		return BranchResult{}, err
	}
	if r.Status == 404 {
		return BranchResult{}, ErrBranchOld
	}
	m := chatJmap(r.JSON)
	if e := chatJmap(m["error"]); e != nil {
		code, _ := e["code"].(string)
		msg, _ := e["message"].(string)
		return BranchResult{}, &BranchError{Code: code, Msg: BranchErrorMessage(code, msg)}
	}
	if !r.OK {
		return BranchResult{}, fmt.Errorf("The computer answered with HTTP %d.", r.Status)
	}
	out := BranchResult{}
	out.PaneID, _ = m["pane_id"].(string)
	out.SessionID, _ = m["session_id"].(string)
	out.Text, _ = m["text"].(string)
	if out.PaneID == "" {
		return BranchResult{}, errors.New("Couldn't open the branched chat.")
	}
	return out, nil
}
