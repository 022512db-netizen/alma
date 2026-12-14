package server

import (
	"context"
	"errors"
	"log"

	"github.com/yetone/alma/server-go/internal/embeddings"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/toolgen"
	"github.com/yetone/alma/server-go/internal/toolgroupsummary"
	"github.com/yetone/alma/server-go/internal/toolmodel"
)

func (s *Server) newToolGroupSummaryService() *toolgroupsummary.Service {
	st := &providers.Streamer{DB: s.DB}
	if s.Bridge != nil {
		st.ResolveSystemProxy = s.systemProxy
	}
	gen := &toolgen.Service{DB: s.DB, Net: st}

	return &toolgroupsummary.Service{
		DB: s.DB,
		HasModel: func(_ context.Context) bool {
			db := s.DB()
			if db == nil {
				return false
			}
			res, err := toolmodel.Resolve(db, false)
			if err != nil || res == nil {
				return false
			}
			m, _ := res.Val("model").(string)
			return m != ""
		},
		Generate: func(ctx context.Context, system, prompt string) (string, string, error) {
			db := s.DB()
			if db == nil {
				return "", "", nil
			}
			res, err := toolmodel.Resolve(db, false)
			if err != nil || res == nil {
				return "", "", err
			}
			model, _ := res.Val("model").(string)
			if model == "" {
				return "", "", nil
			}
			pid, mid, ok := embeddings.ParseModelString(model)
			if !ok {
				return "", "", nil
			}
			raw, _, err := gen.Text(ctx, pid, mid, system, prompt, toolgen.Usage{Purpose: "tool", MinReasoning: true})
			if errors.Is(err, toolgen.ErrNode) && s.Bridge != nil {
				raw, _, err = s.Bridge.CrystalSmallText(ctx, system, prompt)
				return jsonx.TrimJS(raw), model, err
			}
			if err != nil {
				return "", model, err
			}
			return jsonx.TrimJS(raw), model, nil
		},
		OnAlmaSummary: func(threadID, messageID, segmentKey string, summaries *toolgroupsummary.SummaryText) {
			if s.Threads == nil || summaries == nil {
				return
			}
			data := jsonx.NewObject()
			data.Set("segmentKey", segmentKey)
			data.Set("messageId", messageID)
			data.Set("threadId", threadID)
			data.Set("summaries", summaries.Object())
			if err := s.Threads.Broadcast(context.Background(), "tool_group_summary", data, nil); err != nil {
				log.Printf("[ToolGroupSummary] broadcast failed: %v", err)
			}
		},
		OnHerdrSummary: func(paneID, sessionID, segmentKey string, summaries *toolgroupsummary.SummaryText) {
			if s.herdrSvc == nil || summaries == nil {
				return
			}
			s.herdrSvc.BroadcastStepSummary(paneID, sessionID, segmentKey, summaries)
		},
	}
}
