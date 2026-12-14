package herdr

import (
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/toolgroupsummary"
)

// BroadcastStepSummary pushes a newly generated step-group summary to every
// open /ws/herdr/chat stream watching the pane or session.
func (s *Service) BroadcastStepSummary(paneID, sessionID, segmentKey string, summaries *toolgroupsummary.SummaryText) {
	if s == nil || segmentKey == "" || summaries == nil {
		return
	}
	s.chatStreamsMu.Lock()
	var targets []*ChatStream
	for c := range s.chatStreams {
		if (paneID != "" && c.pane == paneID) || (sessionID != "" && c.sessionID == sessionID) {
			targets = append(targets, c)
		}
	}
	s.chatStreamsMu.Unlock()
	if len(targets) == 0 {
		return
	}
	msg := obj("type", "step_summary", "segment_key", segmentKey, "summaries", summaries.Object())
	for _, c := range targets {
		c.sendStepSummary(msg)
	}
}

func (s *Service) registerChatStream(c *ChatStream) {
	s.chatStreamsMu.Lock()
	if s.chatStreams == nil {
		s.chatStreams = map[*ChatStream]struct{}{}
	}
	s.chatStreams[c] = struct{}{}
	s.chatStreamsMu.Unlock()
}

func (s *Service) unregisterChatStream(c *ChatStream) {
	s.chatStreamsMu.Lock()
	delete(s.chatStreams, c)
	s.chatStreamsMu.Unlock()
}

// stepSummariesRoute is POST /api/herdr/step-summaries: reads persisted
// summaries for Herdr step groups and optionally enqueues background
// generation for cache misses without blocking the response.
func (s *Service) stepSummariesRoute(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if s.StepSummaries == nil {
		return httpx.ErrDefer
	}
	b, ok := b88Body(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	rawGroups, ok := b.Val("groups").([]any)
	if !ok {
		rpcError(w, r, http.StatusBadRequest, "bad_request", "groups[] is required")
		return nil
	}
	paneID, _ := b.Val("pane_id").(string)
	sessionID, _ := b.Val("session_id").(string)
	generate := true
	if g, ok := b.Val("generate").(bool); ok {
		generate = g
	}

	const maxGroups = 100
	groups := make([]toolgroupsummary.HerdrGroupReq, 0, min(len(rawGroups), maxGroups))
	for _, item := range rawGroups {
		if len(groups) >= maxGroups {
			break
		}
		goObj, ok := jsonx.AsObject(item)
		if !ok {
			continue
		}
		rawTools, _ := goObj.Val("tools").([]any)
		tools := make([]toolgroupsummary.ToolCall, 0, len(rawTools))
		ids := make([]string, 0, len(rawTools))
		for _, ti := range rawTools {
			to, ok := jsonx.AsObject(ti)
			if !ok {
				continue
			}
			id, _ := to.Val("id").(string)
			name, _ := to.Val("name").(string)
			summary, _ := to.Val("summary").(string)
			arg, _ := to.Val("arg").(string)
			isErr, _ := to.Val("is_error").(bool)
			if id != "" {
				ids = append(ids, id)
			}
			if name == "" && summary == "" && arg == "" {
				continue
			}
			tools = append(tools, toolgroupsummary.ToolCall{
				ID:      id,
				Name:    name,
				Summary: summary,
				Arg:     arg,
				IsError: isErr,
			})
		}
		key, _ := goObj.Val("segment_key").(string)
		key = strings.TrimSpace(key)
		if key == "" && len(ids) > 0 {
			key = toolgroupsummary.SegmentKey("herdr", ids)
		}
		if key == "" {
			continue
		}
		firstID, _ := goObj.Val("first_item_id").(string)
		ctxText, _ := goObj.Val("context").(string)
		var thinking []string
		if rawTh, ok := goObj.Val("thinking").([]any); ok {
			for _, th := range rawTh {
				if str, ok := th.(string); ok && strings.TrimSpace(str) != "" {
					thinking = append(thinking, str)
				}
			}
		}
		groups = append(groups, toolgroupsummary.HerdrGroupReq{
			SegmentKey:  key,
			FirstItemID: firstID,
			Tools:       tools,
			Thinking:    thinking,
			Context:     ctxText,
		})
	}

	found, pending, err := s.StepSummaries.ResolveHerdrBatch(r.Context(), paneID, sessionID, groups, generate)
	if err != nil {
		rpcError(w, r, http.StatusInternalServerError, "summary_failed", err.Error())
		return nil
	}
	sumObj := jsonx.NewObject()
	for k, v := range found {
		if v != nil {
			sumObj.Set(k, v.Object())
		}
	}
	pendArr := make([]any, len(pending))
	for i, k := range pending {
		pendArr[i] = k
	}
	httpx.JSON(w, r, http.StatusOK, obj("summaries", sumObj, "pending", pendArr))
	return nil
}
