package server

// G137: herdr's phone pushes on Go, with herdr on Go (G136). Node's
// registerHerdrRoutes gave its service firePhoneAgentNotification (an
// agent that needs you) and mobilePush.updateActivity (the Live
// Activity); under ALMA_GO_HERDR=1 the runtime raises them here and the
// Go push sender (push.go) sends them through the relay socket, whether
// Node is up or not, as Node has no herdr service then.

import (
	"context"
	"log"
	"time"

	"github.com/yetone/alma/server-go/internal/herdr"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/mobilepush"
)

// herdrAgentPush is firePhoneAgentNotification.
func (s *Server) herdrAgentPush(a herdr.AgentAlert) {
	if s.Push == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db := s.DB()
	if db == nil {
		return
	}
	if !herdrEnabledStored(ctx, db) {
		return
	}
	if has, err := mobilepush.HasDevices(ctx, db); err != nil || !has {
		return
	}
	if s.atDesk() {
		return
	}
	c := mobilepush.Content{ThreadID: "herdr:" + a.PaneID, Title: a.Title, Body: a.Body, Kind: "agent", Data: [][2]string{{"paneId", a.PaneID}}}
	// Buttons on the notification (the phone registers these categories).
	if a.Actions != "" {
		c.Category = "herdr." + a.Actions
	}
	if a.Screen != "" {
		c.Data = append(c.Data, [2]string{"screen", a.Screen})
	}
	// The same terminal seen by every computer of an hc mesh.
	if a.MeshKey != "" {
		c.Mesh = &mobilepush.Mesh{Core: a.MeshCore, Key: a.MeshKey, Own: a.MeshOwn}
	}
	frame, err := s.Push.Notify(ctx, c)
	if err != nil {
		log.Printf("[AgentNotification] phone push: %v", err)
		return
	}
	if frame != nil {
		log.Printf("[AgentNotification] phone push queued { paneId: %s }", a.PaneID)
	}
}

// herdrActivityPush is mobilePush?.updateActivity(push).
func (s *Server) herdrActivityPush(push *jsonx.Object) {
	if s.Push == nil {
		return
	}
	if db := s.DB(); db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		enabled := herdrEnabledStored(ctx, db)
		cancel()
		if !enabled {
			return
		}
	}
	s.Push.UpdateActivity(push)
}
