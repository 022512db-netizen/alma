package server

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// serveQuestionsWS is /ws/handoff/user-questions, behind the revoked-device
// check Node's upgrade handler runs.
func (s *Server) serveQuestionsWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	if s.revoked(r.Context(), r.Header) {
		_ = conn.Close(4403, "device_revoked")
		return
	}
	s.Questions.Stream(r.Context(), conn)
}

// pushQuestion sends a shown card's first question to the paired phones.
func (s *Server) pushQuestion(ev []byte) {
	v, err := jsonx.Parse(ev)
	if err != nil {
		return
	}
	o, _ := jsonx.AsObject(v)
	if o == nil || o.Val("type") != "show" {
		return
	}
	req, _ := jsonx.AsObject(o.Val("request"))
	if req == nil {
		return
	}
	threadID, _ := req.Val("threadId").(string)
	requestID, _ := req.Val("requestId").(string)
	qs, _ := req.Val("questions").([]any)
	if threadID == "" || len(qs) == 0 {
		return
	}
	first, _ := jsonx.AsObject(qs[0])
	if first == nil {
		return
	}
	header, _ := first.Val("header").(string)
	question, _ := first.Val("question").(string)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.Bridge.MobileQuestion(ctx, threadID, requestID, header, question); err != nil {
		log.Printf("[QuestionNotification] phone push failed: %v", err)
	}
}
