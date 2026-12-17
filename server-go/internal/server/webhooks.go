package server

import (
	"context"
	"errors"
	"log"
	"strconv"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/webhooks"
)

// webhookDeliver starts the work a webhook delivery asks for (Discord:
// Taichi94): a background run of the personal agent, a message in its inbox
// (triaged like mail), or a turn in a thread the trigger names.
func (s *Server) webhookDeliver(host *personal.NodeHost) webhooks.Deliverer {
	return func(ctx context.Context, w webhooks.Work) (string, error) {
		t := w.Trigger
		if t.Target == webhooks.TargetThread {
			if !host.ThreadExists(ctx, t.ThreadID) {
				return "", errors.New("thread " + t.ThreadID + " not found")
			}
			model := t.Model
			if model == "" {
				model = host.ThreadModel(ctx, t.ThreadID)
			}
			if model == "" {
				model = host.DefaultModel(ctx)
			}
			if model == "" {
				return "", errors.New("no model configured")
			}
			meta := jsonx.NewObject()
			meta.Set("webhook", t.Name)
			if w.Delivery != "" {
				meta.Set("webhookDelivery", w.Delivery)
			}
			// StartTurn returns when the turn ends; the delivery is done once
			// it has started, so it runs on past this call's deadline.
			go func() {
				if err := host.StartTurn(context.Background(), t.ThreadID, model, w.Text, "webhook", meta, ""); err != nil {
					log.Printf("[Webhooks] %s: turn in %s: %v", t.Name, t.ThreadID, err)
				}
			}()
			return t.ThreadID, nil
		}
		if err := s.lazyRoute(ctx, personal.Group); err != nil {
			return "", err
		}
		a := s.Personal.Current()
		if a == nil {
			return "", errors.New("the personal agent is not running")
		}
		var run *jsonx.Object
		var err error
		if t.Target == webhooks.TargetInbox {
			run, _, err = a.Inbound(ctx, personal.InboundMessage{Source: "webhook", From: t.Name, Subject: w.Title, Text: w.Text, ThreadKey: t.Name})
		} else {
			run, err = a.Dispatch(ctx, personal.DispatchInput{Title: w.Title, Task: w.Text, Model: t.Model, Busy: true,
				Origin: "webhook", Note: "Started by webhook " + strconv.Quote(t.Name) + ", not by the user."})
		}
		if err != nil {
			return "", err
		}
		if run == nil {
			return "", nil
		}
		return jsonx.ToString(run.Val("threadId")), nil
	}
}
