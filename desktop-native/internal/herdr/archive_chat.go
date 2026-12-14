package herdr

// Read-only transcript fetches for archived chats: GET /api/herdr/archive/chat
// and GET /api/herdr/archive/subagent. Neither endpoint starts a terminal/CLI
// or changes the archived state.

import (
	"context"
	"strconv"
)

// ArchiveChatResult is what GET /api/herdr/archive/chat answers.
type ArchiveChatResult struct {
	// Phase: ready | unavailable | outdated | failed.
	Phase     string
	Code      string
	Message   string
	Status    int
	SessionID string
	Page      *ChatPage
	Settings  *AgentSettings
	Home      string
}

// ArchiveChat reads one page of an archived chat's transcript (read-only).
// Pass before < 0 for the latest page.
func (b *ChatBackend) ArchiveChat(ctx context.Context, id string, before, limit int) ArchiveChatResult {
	if limit <= 0 {
		limit = 200
	}
	q := "/api/herdr/archive/chat?id=" + chatEncodeURI(id) + "&limit=" + strconv.Itoa(limit)
	if before >= 0 {
		q += "&before=" + strconv.Itoa(before)
	}
	r, err := b.Get(ctx, q)
	if err != nil {
		return ArchiveChatResult{Phase: "failed", Message: err.Error()}
	}
	j := chatJmap(r.JSON)
	if e := chatJmap(j["error"]); e != nil {
		code, _ := e["code"].(string)
		msg, _ := e["message"].(string)
		switch code {
		case "not_found", "transcript_not_found", "no_agent_session", "unsupported_agent":
			return ArchiveChatResult{Phase: "unavailable", Code: code, Message: msg, Status: r.Status}
		default:
			if msg == "" {
				msg = code
			}
			return ArchiveChatResult{Phase: "failed", Code: code, Message: msg, Status: r.Status}
		}
	}
	page := ParseChatPage(j["page"])
	if page == nil {
		if r.Status == 404 {
			return ArchiveChatResult{Phase: "outdated", Status: r.Status}
		}
		return ArchiveChatResult{Phase: "failed", Status: r.Status}
	}
	sid, _ := j["session_id"].(string)
	home, _ := j["home"].(string)
	return ArchiveChatResult{
		Phase:     "ready",
		SessionID: sid,
		Page:      page,
		Settings:  ParseAgentSettings(j["settings"]),
		Home:      home,
	}
}

// ArchiveSubagent reads a subagent's transcript inside an archived chat (read-only).
func (b *ChatBackend) ArchiveSubagent(ctx context.Context, id, toolID string, limit int) SubagentResult {
	if limit <= 0 {
		limit = 400
	}
	r, err := b.Get(ctx, "/api/herdr/archive/subagent?id="+chatEncodeURI(id)+"&tool="+chatEncodeURI(toolID)+"&limit="+strconv.Itoa(limit))
	if err != nil {
		return SubagentResult{Phase: "failed", Message: err.Error()}
	}
	j := chatJmap(r.JSON)
	if code, _ := chatJmap(j["error"])["code"].(string); code != "" {
		if code == "subagent_not_found" || code == "not_found" || code == "transcript_not_found" {
			return SubagentResult{Phase: "missing", Done: true}
		}
		return SubagentResult{Phase: "failed", Message: code, Done: true}
	}
	page := ParseChatPage(j["page"])
	if page == nil {
		if r.Status == 404 {
			return SubagentResult{Phase: "outdated", Done: true}
		}
		return SubagentResult{Phase: "failed", Status: r.Status, Done: true}
	}
	a := chatJmap(j["agent"])
	out := SubagentResult{Phase: "ready", Items: page.Items, Done: true, Finished: true}
	out.Type, _ = a["type"].(string)
	if fin, ok := a["finished"].(bool); ok {
		out.Finished = fin
	}
	return out
}
