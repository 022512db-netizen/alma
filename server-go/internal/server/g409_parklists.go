package server

// G409: a park leaves Go every plugin list a dormant plugin's reads need.
// The kept answers (pluginListCache) were filled only by the reads Node
// answered and by the refresh a key change starts (G325). That refresh
// asks for the image model list only when the file held one under the old
// key, and for nothing when the change came while Node was not up, so a
// list could stay missing for good. A list missing at park time is the
// next wake: native.log, "wake bridge ImagePluginModels <-
// providers.(*Service).ImageModels" three hours into a launch Go served
// alone, and "wake bridge PluginModels" two seconds after a park. Before
// it parks, the parker asks the Node still up for each list the file has
// no answer for under the current key.
//
// Kill switch ALMA_NODE_PARK_FILL_LISTS=1.

import (
	"context"
	"os"
	"time"
)

const (
	pluginProvidersPath = "/__alma_go/plugin-providers"
	pluginModelsPath    = "/__alma_go/plugin-models"
)

// parkPluginListsWait bounds the list reads before a park.
var parkPluginListsWait = 10 * time.Second

// missing is the lists the file has no answer for under the current key
// (none when the key cannot tell: nothing would be kept).
func (c *pluginListCache) missing(ctx context.Context) []string {
	k := c.key(ctx)
	if k == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	var out []string
	for _, p := range []string{pluginProvidersPath, pluginModelsPath, pluginImageModelsPath} {
		if e, ok := c.file.Lists[p]; !ok || c.file.Key != k || e.List == nil {
			out = append(out, p)
		}
	}
	return out
}

// parkPluginLists asks the Node about to park for the lists Go could not
// answer once it is parked (each settled answer is kept by the bridge).
func (s *Server) parkPluginLists(ctx context.Context) {
	if s.plugLists == nil || s.Bridge == nil || os.Getenv("ALMA_NODE_PARK_FILL_LISTS") == "1" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, parkPluginListsWait)
	defer cancel()
	for _, p := range s.plugLists.missing(ctx) {
		switch p {
		case pluginProvidersPath:
			_, _ = s.Bridge.PluginProviders(ctx)
		case pluginModelsPath:
			_, _ = s.Bridge.PluginModels(ctx)
		case pluginImageModelsPath:
			_, _ = s.Bridge.ImagePluginModels(ctx)
		}
	}
}
