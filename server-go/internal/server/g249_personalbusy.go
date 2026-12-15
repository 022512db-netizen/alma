package server

// G249: the personal main conversation's busy fork in Go (threads
// busyfork.go hooks it into the steer of a live Go turn). Node's WS
// handler ran it once goTurnSteerAdd handed the frame back
// ("personal-main"), which woke Node for every message sent to the
// personal agent while it worked (native.log: "steer of go turn …
// handed to Node (personal-main)", then "outcome fork"). Ported from
// electron/server.ts forkBusyMainTurn / answerBusyMainTurn /
// dispatchBusyRun.

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/yetone/alma/server-go/internal/cronops"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/threads"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// busyAgent is the personal agent as the fork uses it (*personal.Agent).
type busyAgent interface {
	SideReplyFor(ctx context.Context, userMessageID, text, context_ string) (personal.SideReply, bool)
	DispatchWhileBusy(ctx context.Context, threadID, text, contextFile, userMessageID string) *jsonx.Object
	BusyDispatchWords(ctx context.Context, userMessageID, text, sideReply string) (string, bool)
	ReplyTarget(ctx context.Context, threadID string, opts *jsonx.Object) any
}

// busyAnswerGo runs answerBusyMainTurn (void, in Node); tests run it inline.
var busyAnswerGo = func(f func()) { go f() }

// personalAgentOf is the started personal agent, nil for none.
func (s *Server) personalAgentOf() busyAgent {
	if s.Personal == nil {
		return nil
	}
	if a := s.Personal.Current(); a != nil {
		return a
	}
	return nil
}

// personalBusyFork is threads.BusyForkFunc over ths and agentOf.
func (s *Server) personalBusyFork(ths *threadshttp.Service, agentOf func() busyAgent) threads.BusyForkFunc {
	return func(ctx context.Context, threadID string, userMessage, metadata json.RawMessage,
		push func(ctx context.Context, typ string, data any) error, committed func(threadID, rowID, message string),
		requeue func(rowID string, msg *jsonx.Object)) (bool, string) {
		agent := agentOf()
		if agent == nil {
			return false, "personal agent"
		}
		if ths == nil || ths.Reindex == nil {
			return false, "off"
		}
		text, why := busyForkText(userMessage)
		if why != "" || text == "" {
			return false, why
		}
		// A reply to an earlier message: the side reply and the run need
		// the quote too, or "this" in the text is a guess.
		var metaObj *jsonx.Object
		if len(metadata) > 0 {
			if v, err := jsonx.Parse(metadata); err == nil {
				if o, ok := jsonx.AsObject(v); ok {
					metaObj = o
				}
			}
		}
		note, err := threadshttp.ReplyOrCitesNote(metaObj)
		if err != nil {
			return false, "replyTo excerpt"
		}
		askText := text
		if note != "" {
			askText = note + "\n\n" + text
		}
		// The context is read before the write; it is a courtesy.
		context_ := ""
		if rows, ok := s.personalActivePath(ctx, threadID); ok {
			context_ = cronops.RecentConversation(rows)
		}
		out, msg, _, why := ths.SavePersonalBusyUser(ctx, threadID, userMessage, metadata, push, committed)
		if why != "" {
			return false, why
		}
		savedID, _ := out.Val("id").(string)
		if out.Val("broadcast") != true {
			ths.PersonalBusyIndexed(ctx, threadID, savedID)
		}
		log.Printf("[Personal] thread %s: row %s appended to the main path by Go", threadID, savedID)
		busyAnswerGo(func() {
			bg := context.Background()
			if err := s.answerBusyMain(bg, ths, agent, threadID, savedID, askText, context_, push, func() { requeue(savedID, msg) }); err != nil {
				log.Printf("[Personal] side reply failed: %v", err)
				// Nothing took it: the main conversation's next turn answers it.
				_, err := ths.UpdateMessageMetadataWith(bg, savedID, func(cur any) (*jsonx.Object, error) {
					if o, ok := jsonx.AsObject(cur); ok && jsonx.Truthy(o.Val("personalDispatch")) {
						return nil, errBusyDispatched
					}
					return busyPatch("personalBusy", false), nil
				})
				if err != nil && err != errBusyDispatched {
					log.Printf("[Personal] thread %s: personalBusy of %s not cleared: %v", threadID, savedID, err)
				}
			}
		})
		return true, ""
	}
}

type busyErr string

func (e busyErr) Error() string { return string(e) }

const errBusyDispatched = busyErr("dispatched")

func busyPatch(k string, v any) *jsonx.Object {
	p := jsonx.NewObject()
	p.Set(k, v)
	return p
}

// busyForkText is forkBusyMainTurn's check and text: a user message of
// text parts only, joined by newlines and trimmed ("" with no why: not
// the fork's). why != "": Node's (a part's text that is not a string).
func busyForkText(userMessage json.RawMessage) (string, string) {
	v, err := jsonx.Parse(userMessage)
	um, ok := jsonx.AsObject(v)
	if err != nil || !ok || um.Val("role") != "user" {
		return "", ""
	}
	parts, _ := um.Val("parts").([]any)
	if len(parts) == 0 {
		return "", ""
	}
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		po, ok := jsonx.AsObject(p)
		if !ok || po.Val("type") != "text" {
			return "", ""
		}
		switch t := po.Val("text").(type) {
		case string:
			texts = append(texts, t)
		case nil:
			texts = append(texts, "")
		default:
			return "", "text"
		}
	}
	return jsonx.TrimJS(strings.Join(texts, "\n")), ""
}

// answerBusyMainTurn: a side reply, else a background run, else the turn
// in progress (requeue).
func (s *Server) answerBusyMain(ctx context.Context, ths *threadshttp.Service, agent busyAgent, threadID, savedID, text, context_ string,
	push func(ctx context.Context, typ string, data any) error, requeue func()) error {
	// Work gets the "on it" ack before it is dispatched.
	side, sideOK := agent.SideReplyFor(ctx, savedID, text, context_)
	say := func(reply, runID string) error {
		// Quotes the message it answers once other rows landed under it.
		replyTo := agent.ReplyTarget(ctx, threadID, busyPatch("to", savedID))
		_, err := ths.PersonalSay(ctx, threadID, reply, runID, replyTo, push)
		return err
	}
	switch {
	case sideOK && side.Same:
		if err := say(side.Reply, ""); err != nil {
			return err
		}
		log.Printf("[Personal] busy main conversation: same request as the turn in progress, folded into it")
	case sideOK && !side.Work:
		if err := say(side.Reply, ""); err != nil {
			return err
		}
		log.Printf("[Personal] busy main conversation: answered on the side")
		return nil
	}
	var run *jsonx.Object
	if !(sideOK && side.Same) {
		run = agent.DispatchWhileBusy(ctx, threadID, text, s.herdrContextFile(ctx, threadID), savedID)
	}
	if run != nil {
		runID, _ := run.Val("id").(string)
		if _, err := ths.UpdateMessageMetadata(ctx, savedID, busyPatch("personalDispatch", run.Val("id"))); err != nil {
			return err
		}
		reply := ""
		if sideOK {
			reply = side.Reply
		}
		if words, ok := agent.BusyDispatchWords(ctx, savedID, text, reply); ok && words != "" {
			if err := say(words, runID); err != nil {
				return err
			}
		}
		runThread, _ := run.Val("threadId").(string)
		log.Printf("[Personal] busy main conversation: message became run %s in %s", runID, runThread)
		return nil
	}
	// No run: the turn in progress takes it, or a turn of its own.
	if _, err := ths.UpdateMessageMetadata(ctx, savedID, busyPatch("personalBusy", false)); err != nil {
		return err
	}
	requeue()
	return nil
}
