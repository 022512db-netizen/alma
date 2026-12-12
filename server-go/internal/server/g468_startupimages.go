package server

// G468: startup's cleanupStaleToolStates writes a message with gallery
// images with turns' row-image code (updateMessageContent's gallery rows),
// as threadshttp does for G376. Kill switch ALMA_NODE_ROW_IMAGES=1 (turns).

import (
	"context"
	"database/sql"
	"os"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/startup"
	"github.com/yetone/alma/server-go/internal/turns"
)

func (s *Server) startupOptions() startup.Options {
	if s.cfg.DataDir == "" || s.cfg.PublicPort <= 0 || os.Getenv("ALMA_NODE_ROW_IMAGES") == "1" {
		return startup.Options{}
	}
	dataDir, port := s.cfg.DataDir, s.cfg.PublicPort
	return startup.Options{Images: func(ctx context.Context, tx *sql.Tx, threadID, id string, msg *jsonx.Object, updatedAt string) (bool, error) {
		return turns.RewriteImageRow(ctx, tx, dataDir, port, threadID, id, msg, updatedAt)
	}}
}
