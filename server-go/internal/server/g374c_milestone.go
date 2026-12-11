package server

import (
	"context"
	"log"
	"os"
)

// rearviewMilestone is the Go-owned rearview ledger reaching a milestone.
// Node's showMilestone is the headless electron-shim Notification, whose
// isSupported() is false, so the bridge call only woke an idle Node to do
// nothing (G374c). Kill switch ALMA_NODE_REARVIEW_MILESTONE=1 calls it
// again.
func (s *Server) rearviewMilestone(hit float64) {
	if os.Getenv("ALMA_NODE_REARVIEW_MILESTONE") != "1" || s.Bridge == nil {
		return
	}
	if err := s.Bridge.RearviewMilestone(context.Background(), hit); err != nil {
		log.Printf("[Rearview] milestone %v: %v", hit, err)
	}
}
