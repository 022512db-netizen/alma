package server

// G211: the heartbeat stays in Go after Node wakes. G22/G36 ran Go's
// heartbeat timer and ticks only while Node was idle; Node's
// initializeHeartbeatService then took it (op start) and every tick went
// to Node's runTick. Now a launch whose heartbeat Go took keeps it for the
// whole run, as G208/G209 keep loops and scheduled sends:
//
//   - the first to decide owns it: Go's idle launch (selfStartSchedulers,
//     hbTake) or Node's first start (nodeMoreEnv, hbGoNodeEnv). A launch
//     that starts Node at once leaves it Node's, as before;
//   - Node started after Go took it is told ALMA_GO_HEARTBEAT=1: it wires
//     its HeartbeatService but does not start it, and does not send Go op
//     start or stop;
//   - the ticks stay Go's (heartbeat.Service.Owned): the turn goes to
//     Node's handler (threads.StartTurn), its end comes back in Node's
//     broadcast (Threads.OnBroadcast), the group patrol reads Node's
//     Telegram groups (op groups) and clears them (op clear-skipped);
//   - the routes are Go's whether Node is idle or not;
//   - a tick Go cannot run hands the heartbeat to Node (op adopt,
//     hbRelease) for the rest of the run.
//
// Kill switch ALMA_NODE_HEARTBEAT_WOKEN=1: G22 as it was (Node takes the
// heartbeat when it wakes).

import (
	"context"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

const (
	hbGoKey     = "ALMA_GO_HEARTBEAT"         // told to Node: no HeartbeatService start
	hbWokenKill = "ALMA_NODE_HEARTBEAT_WOKEN" // G22: Node takes it on waking
)

// hbOwnable: this launch can keep its heartbeat in Go after Node wakes.
func (s *Server) hbOwnable() bool {
	return os.Getenv(hbWokenKill) != "1" && s.heartbeatSelfStarts() && lazyIdleOn("HEARTBEAT") && s.Heartbeat.GoRuns()
}

// hbTake decides for Go at an idle launch.
func (s *Server) hbTake() bool {
	return s.hbOwnable() && s.hbOwner.CompareAndSwap(loopOwnerNone, loopOwnerGo)
}

// hbOwned: Go holds the heartbeat (G211).
func (s *Server) hbOwned() bool { return s.hbOwner.Load() == loopOwnerGo }

// hbRelease is heartbeat.Service.Release: Node holds it from now on.
func (s *Server) hbRelease() bool { return s.hbOwner.CompareAndSwap(loopOwnerGo, loopOwnerNode) }

// hbGoNodeEnv is nodeMoreEnv's part: an undecided launch gives the
// heartbeat to the Node starting now; Go's is told to Node.
func (s *Server) hbGoNodeEnv() []string {
	s.hbOwner.CompareAndSwap(loopOwnerNone, loopOwnerNode)
	if !s.hbOwned() {
		return nil
	}
	return []string{hbGoKey + "=1"}
}

// hbNodeUp: Go holds the heartbeat and Node runs, so Node's Telegram bot
// is there to ask.
func (s *Server) hbNodeUp() bool {
	return s.hbOwned() && !s.nodeIdle() && s.Bridge != nil
}

// heartbeatTelegramGroups is the patrol's Telegram part with Node up:
// messageBridge.getGroupChatStatus(), each {..., platform: 'telegram'}.
func (s *Server) heartbeatTelegramGroups() []any {
	if !s.hbNodeUp() {
		return nil
	}
	b := jsonx.NewObject()
	b.Set("op", "groups")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	v, err := s.Bridge.Heartbeat(ctx, b)
	if err != nil {
		return nil
	}
	o, ok := jsonx.AsObject(v)
	if !ok {
		return nil
	}
	list, _ := o.Val("result").([]any)
	return list
}

// heartbeatTelegramClear is clearGroupSkipped for a Telegram chat (a
// number) with Node up.
func (s *Server) heartbeatTelegramClear(chatID any) {
	if !s.hbNodeUp() {
		return
	}
	b := jsonx.NewObject()
	b.Set("op", "clear-skipped")
	b.Set("chatId", chatID)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = s.Bridge.Heartbeat(ctx, b)
}
