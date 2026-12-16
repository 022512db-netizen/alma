package server

// G252: a plugin list read is not use of a Node the parker would park.
// With dormant plugins enabled (G46b), the Node a need woke answered every
// GET /api/providers, /api/models and image model list for the rest of its
// life, and each such read was use (bridgeDemand): the native app reads the
// provider list every few seconds, so the parker never found Node unused
// for its window (native.log: 423 /__alma_go/plugin-providers in two hours
// of a Node woken at launch, never parked). A read whose answer Go keeps
// for the plugin set as it stands (pluginListCache, the same answer an idle
// Node's reads get) is no longer use: Node answers it while awake, and once
// parked Go answers it from what Node last said. A read Go has no answer
// for under the current key is still use (its settled answer is kept).
//
// Kill switch ALMA_NODE_PARK_PLUGIN_LISTS=1: every plugin list read is use,
// as before.

import (
	"context"
	"os"
	"strings"
	"time"
)

// parkPluginListPaths maps the bridge calls that read a plugin list to the
// path their answers are kept under.
var parkPluginListPaths = map[string]string{
	"nodebridge.(*Client).PluginProviders":      "/__alma_go/plugin-providers",
	"nodebridge.(*Client).PluginProvidersEmpty": "/__alma_go/plugin-providers",
	"nodebridge.(*Client).PluginModels":         "/__alma_go/plugin-models",
	"nodebridge.(*Client).ImagePluginModels":    "/__alma_go/image/plugin-models",
}

// parkPluginListKept stands in for the cache lookup in tests.
var parkPluginListKept = func(s *Server, path string) bool {
	if s.plugLists == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, ok := s.plugLists.Get(ctx, path)
	return ok
}

// parkPluginListRead: reason ("bridge <call> <- <caller>") is a plugin
// list read Go keeps an answer for.
func (s *Server) parkPluginListRead(reason string) bool {
	call, ok := strings.CutPrefix(reason, "bridge ")
	if !ok || os.Getenv("ALMA_NODE_PARK_PLUGIN_LISTS") == "1" {
		return false
	}
	call, _, _ = strings.Cut(call, " <- ")
	path, ok := parkPluginListPaths[call]
	return ok && parkPluginListKept(s, path)
}

// G252b: a bridge call that only mirrors Go's state into Node is not use
// either: the capture host a registration hands Node (the native app
// registers again every half minute: 220 /__alma_go/capture-host in two
// hours) and the Chrome Relay's connection state. A Node woken later gets
// both on its own: Resync hands it the host when it becomes ready (G23),
// and it pulls the relay's state at load (B37); the MCP connection state
// too (its mcp client pulls it when it starts). Kill switch
// ALMA_NODE_PARK_FEEDS=1.
var parkStateFeeds = map[string]bool{
	"nodebridge.(*Client).CaptureHost":      true,
	"nodebridge.(*Client).ChromeRelayState": true,
	"nodebridge.(*Client).MCPState":         true,
	"nodebridge.(*Client).NativePower":      true,
	"nodebridge.(*Client).TurnBashFeed":     true, // G252f
}

// G252d: the mobile relay's status report (a Node woken later pulls it with
// its startup sync, G37). Its call carries the other relay ops too, so the
// caller names it.
var parkStateFeedCalls = map[string]bool{
	"nodebridge.(*Client).MobileRelayRT <- server.(*Server).relayStatusFeed": true,
	// G252e: the personal agent's broadcasts and snapshots to an awake Node
	// (its clients'; a parked Node's clients come back to Go, and a woken
	// one gets the snapshot with its start op).
	"nodebridge.(*Client).Personal <- personal.(*NodeHost).feed": true,
	// G328: the plugin update checker's round, and the known updates a
	// park takes back (g328_plugincheck.go).
	"nodebridge.(*Client).Plugins <- server.(*Server).pluginsCheckFeed": true,
	"nodebridge.(*Client).Plugins <- server.(*Server).parkPluginKnown":  true,
	// G331: a turn's activity relevance (g212_turnactivity.go). Go's own
	// answer handed to Node's prepare, or Node's search while Go's model is
	// not loaded: each turn's call kept a Node nothing else used up for
	// another window. A parked Node's answer is none (nodeRelevant), and a
	// turn Node prepares holds Node anyway (genreg).
	"nodebridge.(*Client).ActivityControl <- server.(*Server).nodeRelevant": true,
}

// parkStateFeed: reason is one of parkStateFeeds.
func parkStateFeed(reason string) bool {
	call, ok := strings.CutPrefix(reason, "bridge ")
	if !ok || os.Getenv("ALMA_NODE_PARK_FEEDS") == "1" {
		return false
	}
	if parkStateFeedCalls[call] {
		return true
	}
	call, _, _ = strings.Cut(call, " <- ")
	return parkStateFeeds[call]
}
