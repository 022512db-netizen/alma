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
