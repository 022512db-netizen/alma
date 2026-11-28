package server

import (
	"context"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// phonesPaired is whether a phone has registered for pushes: it can open
// the conversation and answer a tool approval there.
func (s *Server) phonesPaired() bool {
	db := s.DB()
	if db == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_push_devices`).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// pushApproval sends a raised tool-approval card to the paired phones, as
// a question card goes (Node skips it while someone is at the desk).
func (s *Server) pushApproval(req *jsonx.Object) {
	threadID, _ := req.Val("threadId").(string)
	requestID, _ := req.Val("requestId").(string)
	if threadID == "" || requestID == "" {
		return
	}
	title, _ := req.Val("title").(string)
	var what string
	if meta, ok := jsonx.AsObject(req.Val("metadata")); ok {
		what, _ = meta.Val("command").(string)
	}
	what = strings.TrimSpace(what)
	if len(what) > 200 {
		cut := 200
		for cut > 0 && !utf8.RuneStart(what[cut]) {
			cut--
		}
		what = what[:cut] + "…"
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.Bridge.MobileQuestion(ctx, threadID, requestID, title, what); err != nil {
			log.Printf("[ToolApproval] phone push failed: %v", err)
		}
	}()
}
