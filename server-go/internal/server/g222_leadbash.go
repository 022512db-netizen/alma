package server

// G222: a lead chat's Bash runs in Go (its native block), refused as
// bash.ts' leadBashGate refuses it: only `alma` and read-only text
// filters. Before, a lead had no Go block and each Bash call woke Node;
// a remote workspace's Bash, Go's on a Node-prepared turn too, had no
// lead limit at all. Kill: ALMA_NODE_LEAD_BASH=1 (no Go block for a
// lead; the remote one is still gated).

import (
	"os"

	"github.com/yetone/alma/server-go/internal/lead"
)

func leadBashInGo() bool { return os.Getenv("ALMA_NODE_LEAD_BASH") != "1" }

// leadBash is turns.Runner.LeadBash: isLeadThread (the leads Go keeps,
// else their store), then leadBashDenial(leadBashRefusal(command)).
func (s *Server) leadBash(threadID, command string) string {
	if threadID == "" {
		return ""
	}
	isLead := false
	if s.leads != nil {
		isLead = s.leads.IsLeadThread(threadID)
	} else {
		isLead = leadThread(threadID)
	}
	if !isLead {
		return ""
	}
	if why := lead.BashRefusal(command); why != "" {
		return lead.BashDenial(why)
	}
	return ""
}
