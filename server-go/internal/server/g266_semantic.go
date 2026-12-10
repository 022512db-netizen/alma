package server

import (
	"context"
	"errors"
	"log"

	"github.com/yetone/alma/server-go/internal/activity"
)

// activitySemanticGo (G266) is search/semantic's model in Go: the recorder
// is Go's (Node's route drains only then) and Go runs the multilingual
// model (G264). nil: the route is Node's. Drain is
// ActivityEmbedder.drain(), one pass at a time with the schedule's.
func (s *Server) activitySemanticGo() *activity.SemanticRun {
	if !s.recOwned() || !s.localEmbed.Runs(activity.EmbedModel) {
		return nil
	}
	embed := func(ctx context.Context, text string) ([]float32, error) {
		return s.localEmbed.Embed(ctx, activity.EmbedModel, text)
	}
	return &activity.SemanticRun{Embed: embed, Drain: func(ctx context.Context) error {
		db := s.DB()
		if db == nil {
			return errors.New("activity: no database")
		}
		s.recGo.embedRun.Lock()
		defer s.recGo.embedRun.Unlock()
		for {
			n, err := activity.EmbedPass(ctx, db, embed, s.embedSleep, log.Printf)
			if err != nil {
				return err
			}
			if n == 0 {
				return nil
			}
		}
	}}
}
