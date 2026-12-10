package server

// G248: a pickerless send Go entered with Node up is read as the WS handler
// reads it. The desktop's composer sends ["__auto__"] and no MCP servers;
// Node's handler resolves that (resolveClientToolSelection: the thread's
// tools, else the default selection, with the MCP servers it names) before
// prepareTurn, and Go's entry kept the frame as sent. Go's analyses tools
// section then listed no MCP tools and its tools-keys no servers, so every
// such send on a thread with MCP servers stayed in Node (native.log
// 2026-12-10 20:22:58: "body analyses tools: mismatch; body tools-keys:
// mismatch", "[Tools] pickerless send … default-auto (1 tools, 2 MCP
// servers)"). The idle driver already read it so (idleToolSelection).

import (
	"context"
	"database/sql"
	"log"
	"os"

	"github.com/yetone/alma/server-go/internal/turnprep"
)

// enteredPickerlessInGo: kill switch ALMA_NODE_ENTERED_PICKERLESS=1 (the
// send as sent, as before).
func enteredPickerlessInGo() bool { return os.Getenv("ALMA_NODE_ENTERED_PICKERLESS") != "1" }

// enteredToolSelection is e with a pickerless send read as the WS handler
// reads it (a send with a source is not: the handler skips those). A read
// that fails leaves e as sent: the compare then says so.
func (s *Server) enteredToolSelection(ctx context.Context, db *sql.DB, threadID string, e turnprep.EnteredSend) turnprep.EnteredSend {
	if !enteredPickerlessInGo() || e.Sourced() || !turnprep.PickerlessSend(e.ToolKeys, e.EnabledMCP) {
		return e
	}
	tools, mcp, res, why := s.idleToolSelection(ctx, db, threadID, e.ToolKeys, e.EnabledMCP)
	if why != "" {
		log.Printf("[GoPrepare] thread %s: pickerless send not read in Go (%s)", threadID, why)
		return e
	}
	e.ToolKeys, e.EnabledMCP = tools, mcp
	log.Printf("[GoPrepare] thread %s: pickerless send read as %s", threadID, res)
	return e
}
