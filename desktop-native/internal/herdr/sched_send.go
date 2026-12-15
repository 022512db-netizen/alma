package herdr

// A herdr chat's scheduled send (the server's sched_send.go), the
// counterpart of a thread's /api/threads/:id/scheduled-send: one message
// per pane that the server types in by itself at a time, once the agent is
// idle. The pane's scheduled_send shows it to every client; these set,
// read and cancel it.
//
//	GET    /api/herdr/scheduled-send?pane_id=  → {result: {text, at, created_at} | null}
//	PUT    /api/herdr/scheduled-send {pane_id, text, at} → {result}
//	DELETE /api/herdr/scheduled-send?pane_id=  → {cancelled}

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// ErrScheduledSendOld is the answer of a host whose Alma has no
// scheduled send yet (HTTP 404).
var ErrScheduledSendOld = &ChatAgentError{Msg: "Update Alma on that computer to schedule a send.", Code: "not_found"}

// ScheduledSendBody is the PUT body: text goes out at at (a time already
// past sends as soon as the agent is idle, which is Send now).
func ScheduledSendBody(paneID, text string, at time.Time) map[string]any {
	return map[string]any{"pane_id": paneID, "text": text, "at": at.UnixMilli()}
}

func schedSendPath(paneID string) string {
	return "/api/herdr/scheduled-send?pane_id=" + chatEncodeURI(paneID)
}

func schedSendErr(r ChatResponse) error {
	if r.Status == http.StatusNotFound {
		return ErrScheduledSendOld
	}
	if e := chatJmap(chatJmap(r.JSON)["error"]); e != nil {
		if m, _ := e["message"].(string); m != "" {
			code, _ := e["code"].(string)
			return &ChatAgentError{Msg: m, Code: code}
		}
	}
	return fmt.Errorf("HTTP %d", r.Status)
}

// ScheduledSend is the pane's scheduled send; nil when none is set.
func (b *ChatBackend) ScheduledSend(ctx context.Context, paneID string) (*PaneScheduledSend, error) {
	r, err := b.Get(ctx, schedSendPath(paneID))
	if err != nil {
		return nil, err
	}
	if !r.OK {
		return nil, schedSendErr(r)
	}
	return ParseScheduledSend(chatJmap(r.JSON)["result"]), nil
}

// SetScheduledSend sets the pane's send, replacing the one set before.
func (b *ChatBackend) SetScheduledSend(ctx context.Context, paneID, text string, at time.Time) (*PaneScheduledSend, error) {
	r, err := b.Request(ctx, http.MethodPut, "/api/herdr/scheduled-send", ScheduledSendBody(paneID, text, at), "")
	if err != nil {
		return nil, err
	}
	if !r.OK {
		return nil, schedSendErr(r)
	}
	return ParseScheduledSend(chatJmap(r.JSON)["result"]), nil
}

// CancelScheduledSend takes the pane's send off.
func (b *ChatBackend) CancelScheduledSend(ctx context.Context, paneID string) error {
	r, err := b.Request(ctx, http.MethodDelete, schedSendPath(paneID), nil, "")
	if err != nil {
		return err
	}
	if !r.OK {
		return schedSendErr(r)
	}
	return nil
}
