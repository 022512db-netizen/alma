package server

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/nodechild"
)

// TestG252PluginListsNotUse: a plugin list read Go keeps an answer for is
// not use; one it keeps none for, any other bridge call and the kill
// switch are.
func TestG252PluginListsNotUse(t *testing.T) {
	kept := map[string]bool{"/__alma_go/plugin-providers": true, "/__alma_go/image/plugin-models": true}
	var asked []string
	orig := parkPluginListKept
	parkPluginListKept = func(_ *Server, path string) bool { asked = append(asked, path); return kept[path] }
	t.Cleanup(func() { parkPluginListKept = orig })
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf})}
	use := func(reason string) bool {
		t.Helper()
		s.park.last.Store(0)
		s.parkUse(reason)
		return s.park.last.Load() != 0
	}
	for _, c := range []struct {
		reason string
		use    bool
	}{
		{"bridge nodebridge.(*Client).PluginProviders <- providers.(*Service).List", false},
		{"bridge nodebridge.(*Client).PluginProvidersEmpty <- workspaces.(*Service).consult", false},
		{"bridge nodebridge.(*Client).ImagePluginModels <- media.(*Service).ImageModels", false},
		{"bridge nodebridge.(*Client).PluginModels <- providers.(*Service).Models", true}, // none kept
		{"bridge nodebridge.(*Client).Plugins <- server.(*Server).pluginsHost", true},
		{"proxy GET /api/threads/:id", true},
		{"proxy POST /api/native-power", false},
	} {
		if got := use(c.reason); got != c.use {
			t.Errorf("%s: use %v, want %v", c.reason, got, c.use)
		}
	}
	if len(asked) != 4 {
		t.Errorf("cache asked for %v", asked)
	}
	t.Setenv("ALMA_NODE_PARK_PLUGIN_LISTS", "1")
	if !use("bridge nodebridge.(*Client).PluginProviders <- providers.(*Service).List") {
		t.Error("kill switch: a kept list read is not use")
	}
}

// TestG252PluginListKeptCache: with no list cache nothing is kept.
func TestG252PluginListKeptCache(t *testing.T) {
	if parkPluginListKept(&Server{}, "/__alma_go/plugin-providers") {
		t.Fatal("kept with no cache")
	}
}

// TestG252bStateFeeds: a capture host or Chrome Relay state mirror is not
// use; the relay's reads and the kill switch are.
func TestG252bStateFeeds(t *testing.T) {
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true, Logf: t.Logf})}
	use := func(reason string) bool {
		t.Helper()
		s.park.last.Store(0)
		s.parkUse(reason)
		return s.park.last.Load() != 0
	}
	for _, c := range []struct {
		reason string
		use    bool
	}{
		{"bridge nodebridge.(*Client).CaptureHost <- capturehost.(*Service).register", false},
		{"bridge nodebridge.(*Client).CaptureHost <- capturehost.(*Service).Resync", false},
		{"bridge nodebridge.(*Client).ChromeRelayState <- server.(*Server).chromePushState", false},
		{"bridge nodebridge.(*Client).MCPState <- mcpclient.(*Manager).publish", false},
		{"bridge nodebridge.(*Client).NativePower <- server.(*Server).powerFeed", false},
		{"bridge nodebridge.(*Client).MCPEvent <- server.(*Server).mcpEvent", true},
		{"bridge nodebridge.(*Client).MobileRelayRT <- server.(*Server).relayStatusFeed", false}, // G252d
		{"bridge nodebridge.(*Client).MobileRelayRT <- server.(*Server).relayRT", true},
		{"bridge nodebridge.(*Client).Personal <- personal.(*NodeHost).feed", false}, // G252e
		{"bridge nodebridge.(*Client).TurnBashFeed <- turns.bashFeedCall", false}, // G252f
		{"bridge nodebridge.(*Client).ActivityControl <- server.(*Server).nodeRelevant", false}, // G331
		{"bridge nodebridge.(*Client).ActivityControl <- server.(*Server).activityControl", true},
		{"bridge nodebridge.(*Client).TurnBash <- turns.bashNotify.func1", true},
		{"bridge nodebridge.(*Client).Personal <- personal.(*NodeHost).op", true},
		{"bridge nodebridge.(*Client).ChromeRelayMarkdown <- chromerelay.(*Hub).ReadContent", true},
		{"proxy POST /__alma_go/capture-host", true},
	} {
		if got := use(c.reason); got != c.use {
			t.Errorf("%s: use %v, want %v", c.reason, got, c.use)
		}
	}
	t.Setenv("ALMA_NODE_PARK_FEEDS", "1")
	if !use("bridge nodebridge.(*Client).CaptureHost <- capturehost.(*Service).register") {
		t.Error("kill switch: a capture host mirror is not use")
	}
}
