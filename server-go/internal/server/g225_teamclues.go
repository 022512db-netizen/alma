package server

// G225: a team post that addresses me is read in Go while Node is idle
// (refs.IndexTeamPostClues) instead of waking Node for its time clues.
// Kill switch ALMA_NODE_IDLE_TEAMCLUES=1.

import (
	"context"
	"database/sql"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/providers"
	"github.com/yetone/alma/server-go/internal/refs"
	"github.com/yetone/alma/server-go/internal/toolgen"
)

func teamCluesInGo() bool { return os.Getenv("ALMA_NODE_IDLE_TEAMCLUES") != "1" }

// teamClueReader is the watcher's ReadClues (nil: Node reads them).
func (s *Server) teamClueReader() func(context.Context, *sql.DB, refs.TeamPost, string) (refs.TimeClueResult, error) {
	if !teamCluesInGo() {
		return nil
	}
	small := &crystalReads{Client: s.Bridge, DB: s.DB, Gen: &toolgen.Service{DB: s.DB, Net: &providers.Streamer{DB: s.DB, ResolveSystemProxy: s.Bridge.ResolveProxy}}}
	return func(ctx context.Context, db *sql.DB, p refs.TeamPost, title string) (refs.TimeClueResult, error) {
		res, err := refs.IndexTeamPostClues(ctx, db, small.smallText, p, title)
		if err == nil && p.Addressed {
			log.Printf("[TimeClues] team post %s: read in Go while Node is idle (%s, %d)", p.ID, res.Parser, res.Count)
		}
		return res, err
	}
}
