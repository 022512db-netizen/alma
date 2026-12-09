package server

// G175: the personal agent's attachTask (server.ts: the dispatch route's
// appendAttachmentPaths over recordTurnAttachments) in Go, from the turn's
// files as G142 reads them for herdr, so a dispatch with files no longer
// wakes Node. Anything G142 leaves to Node (a file still to be saved Go
// does not read as Node would), or ALMA_NODE_PERSONAL_NOTICES=1, is Node's.

import (
	"context"
	"os"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/personal"
)

func (s *Server) personalAttachTaskGo(h *personal.NodeHost) {
	if os.Getenv(personalNoticesNodeKey) == "1" {
		return
	}
	h.GoAttachTask = s.attachTaskGo
}

// attachTaskGo is the attachTask lambda; ok false leaves it to Node.
func (s *Server) attachTaskGo(ctx context.Context, task, threadID, messageID string) (string, bool) {
	if threadID == "" {
		return task, true
	}
	var msg *string
	if messageID != "" { // messageId || undefined
		msg = &messageID
	}
	list, ok := s.herdrTurnAttachmentsGo(ctx, threadID, msg)
	if !ok {
		return "", false
	}
	return herdr.AppendAttachmentPathsOf(task, list)
}
