package server

// G328: the plugin update checker is not use of an awake Node. Go runs the
// checker (plugins.Service.Run, every 30 min); while Node is up each round
// reads the plugin host's state from it and hands it the updates found,
// and both bridge calls were use (bridgeDemand). With the parker's window
// at 40 or 80 min after its first parks, a round every half hour kept a
// woken Node up for good (native.log: woken 16:29, the last use before
// every later check a "Plugins <- pluginsHost" call). The round only
// mirrors what Go found into Node, as G252b's feeds do, so it is not use
// now. What Node holds is not lost by a park: before Node is stopped, the
// idle host (G23) takes the known updates it holds (Node drops the entry
// of an update it installs), and the next Node is handed them at its prime
// as before. An idle host's state answer used to show none after a park:
// the prime had handed them over.
//
// Kill switch ALMA_NODE_PARK_PLUGIN_CHECKS=1: a round is use again, and a
// park takes nothing back.

import (
	"context"
	"os"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/plugins"
)

func pluginChecksInGo() bool { return os.Getenv("ALMA_NODE_PARK_PLUGIN_CHECKS") != "1" }

// pluginCheckOp: op is the checker round's state read or set-updates.
func pluginCheckOp(ctx context.Context, op string) bool {
	return (op == "state" || op == "set-updates") && plugins.IsCheck(ctx) && pluginChecksInGo()
}

// pluginsCheckFeed is the round's call to an awake Node; the parker reads
// its name (parkStateFeedCalls).
func (s *Server) pluginsCheckFeed(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	return s.Bridge.Plugins(ctx, op, args)
}

// parkPluginKnownWait bounds the state read before a park.
var parkPluginKnownWait = 5 * time.Second

// parkPluginKnown: the idle host takes the known updates of the Node about
// to be parked. Nothing changes when the host is not Go's (no boot scan) or
// Node does not answer.
func (s *Server) parkPluginKnown(ctx context.Context) {
	if !pluginChecksInGo() || s.Bridge == nil {
		return
	}
	h := &s.plugHost
	h.mu.Lock()
	booted := h.booted
	h.mu.Unlock()
	if !booted {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, parkPluginKnownWait)
	defer cancel()
	o, err := s.Bridge.Plugins(ctx, "state", jsonx.NewObject())
	if err != nil || o == nil {
		return
	}
	if _, threw := o.Get("threw"); threw {
		return
	}
	known, ok := o.Val("knownUpdates").([]any)
	if !ok {
		return
	}
	h.mu.Lock()
	h.known = nil
	if len(known) > 0 {
		h.known = jsonx.DeepClone(known).([]any)
	}
	h.mu.Unlock()
}
