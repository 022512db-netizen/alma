package server

// G46b: dormant plugins (plugins/live.go). A plugin that, when Node last
// activated its code, registered no hook, tool, status-bar item or theme
// and showed no UI while activating only does anything when one of its
// providers or commands is used. A launch whose enabled plugins are all
// dormant starts no Node for them (lazyBootNeed); each use wakes Node
// (the bridge calls and routes that reach it), and the Node woken for a
// dormant plugin is not ready before its plugins are activated and their
// providers registered (dormantPrime), so the call that woke it finds them.
// While Node is idle Go answers what the dormant plugins would show with
// no call: their commands (from Node's report), the plugin host's state
// (as activated), and the plugin provider and model lists of the last
// Node that ran with the same plugins (pluginListCache).
//
// Kill switch ALMA_NODE_GEN_LAZY_DORMANT=1 (plugins.DormantKill).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/plugins"
	"github.com/yetone/alma/server-go/internal/pluginspath"
)

const (
	// pluginLivePath is where Node reports its plugins' liveness
	// (server.ts reportPluginLiveness).
	pluginLivePath = "/__alma_go/plugin-live-node"
	// pluginLiveFile keeps the reports (plugins.LiveStore).
	pluginLiveFile = "go-plugin-live.json"
	// pluginListsFile keeps the dormant plugins' list answers.
	pluginListsFile = "go-plugin-lists.json"
)

// dormantSettleWait bounds how long a Node woken for a dormant plugin
// waits, before it is ready, for its plugins' activation.
var dormantSettleWait = 20 * time.Second

// dormantRefreshDelay batches the provider registry's changes before the
// list answers are kept again.
var dormantRefreshDelay = 2 * time.Second

// dormantSetup installs the live store and the list cache (New).
func (s *Server) dormantSetup() {
	if s.cfg.DataDir == "" || plugins.SetKill() {
		return
	}
	plugins.SetLiveFile(filepath.Join(s.cfg.DataDir, pluginLiveFile))
	c := &pluginListCache{s: s, path: filepath.Join(s.cfg.DataDir, pluginListsFile)}
	s.plugLists = c
	s.Bridge.PluginCache = c
	s.Bridge.PluginSetChanged = c.refreshSoon
}

// servePluginLive takes Node's report (secret already checked).
func (s *Server) servePluginLive(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var rep struct {
		Plugins []struct {
			ID     string            `json:"id"`
			Live   []string          `json:"live"`
			Themes []json.RawMessage `json:"themes"` // G372
		} `json:"plugins"`
		Commands       []json.RawMessage `json:"commands"`
		ManifestThemes bool              `json:"manifestThemes"` // G361
		CodeThemes     bool              `json:"codeThemes"`     // G372
	}
	if err := json.Unmarshal(body, &rep); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	dir, ok := pluginspath.Dir()
	if ok {
		reports := make([]plugins.LiveReport, 0, len(rep.Plugins))
		for _, p := range rep.Plugins {
			if p.ID != "" {
				reports = append(reports, plugins.LiveReport{ID: p.ID, Live: p.Live, ManifestThemes: rep.ManifestThemes, Themes: p.Themes, CodeThemes: rep.CodeThemes})
			}
		}
		if err := plugins.NoteLive(dir, reports, rep.Commands); err != nil {
			log.Printf("[Plugins] liveness report not kept: %v", err)
		}
	}
	if s.plugLists != nil {
		s.plugLists.refreshSoon()
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// dormantPrime is childPrime's step for a Node woken while every enabled
// plugin is dormant: its boot activates them; the call that woke it must
// find them.
func (s *Server) dormantPrime(ctx context.Context, port int) {
	if plugins.DormantKill() || plugins.SetKill() {
		return
	}
	dir, ok := pluginspath.Dir()
	if !ok {
		return
	}
	set := plugins.ReadSet(ctx, s.DB(), dir)
	dormant := set.Dormant()
	if !set.NodeFree() || len(dormant) == 0 {
		return // none, or Node started for the others at launch
	}
	c := nodebridge.New(func() string { return "127.0.0.1:" + strconv.Itoa(port) }, s.Secret)
	ctx, cancel := context.WithTimeout(ctx, dormantSettleWait)
	defer cancel()
	start := time.Now()
	if err := c.PluginsSettled(ctx); err != nil {
		log.Printf("[GoLazy] prime: dormant plugins %s not settled: %v", strings.Join(dormant, ", "), err)
		return
	}
	log.Printf("[GoLazy] prime: dormant plugins %s activated in %s", strings.Join(dormant, ", "), time.Since(start).Round(time.Millisecond))
}

// pluginListCache keeps the plugin list answers of a Node whose enabled
// plugins are all dormant, under the key of what they depend on outside
// Node (plugins.DormantKey and the plugin-provider-* settings), for the
// next launch's idle Node.
type pluginListCache struct {
	s    *Server
	path string

	mu     sync.Mutex
	loaded bool
	file   pluginListsData
	timer  *time.Timer
	// stale: the lists a key change dropped, for refresh to ask again.
	stale map[string]bool
}

type pluginListsData struct {
	Key   string                     `json:"key"`
	Lists map[string]pluginListEntry `json:"lists"`
}

type pluginListEntry struct {
	List  []any `json:"list"`
	Count int   `json:"count"`
}

// key is what the kept answers hold for ("" cannot tell: keep nothing).
func (c *pluginListCache) key(ctx context.Context) string {
	if plugins.DormantKill() {
		return ""
	}
	dir, ok := pluginspath.Dir()
	if !ok {
		return ""
	}
	set := plugins.ReadSet(ctx, c.s.DB(), dir)
	if len(set.Dormant()) == 0 {
		return ""
	}
	k := plugins.DormantKey(set, c.s.cfg.DataDir)
	if k == "" || c.s.Settings == nil {
		return ""
	}
	st, err := c.s.Settings.Stored(ctx)
	if err != nil {
		return ""
	}
	var rows []string
	if st != nil {
		for _, name := range st.Keys() {
			if strings.HasPrefix(name, "plugin-provider-") {
				rows = append(rows, name+"\x00"+jsonx.MarshalString(st.Val(name)))
			}
		}
	}
	sort.Strings(rows)
	h := sha256.Sum256([]byte(k + "\x01" + strings.Join(rows, "\n")))
	return hex.EncodeToString(h[:])
}

func (c *pluginListCache) load() {
	if c.loaded {
		return
	}
	c.loaded = true
	b, err := os.ReadFile(c.path)
	if err != nil {
		return
	}
	if f, ok := parsePluginLists(b); ok {
		c.file = f
	}
}

// encodePluginLists writes the file through jsonx: the lists hold the
// *jsonx.Object values Node's answers parse into, which encoding/json
// writes as {} (no exported fields), so every kept model and provider came
// back empty on the next launch (Discord: ajia).
func encodePluginLists(f pluginListsData) []byte {
	lists := jsonx.NewObject()
	paths := make([]string, 0, len(f.Lists))
	for p := range f.Lists {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		e := f.Lists[p]
		o := jsonx.NewObject()
		o.Set("list", e.List)
		o.Set("count", float64(e.Count))
		lists.Set(p, o)
	}
	root := jsonx.NewObject()
	root.Set("key", f.Key)
	root.Set("lists", lists)
	return jsonx.Marshal(root)
}

// parsePluginLists reads the file back with jsonx, objects kept as
// *jsonx.Object as they were before they were written.
func parsePluginLists(b []byte) (pluginListsData, bool) {
	v, err := jsonx.Parse(b)
	if err != nil {
		return pluginListsData{}, false
	}
	root, ok := jsonx.AsObject(v)
	if !ok {
		return pluginListsData{}, false
	}
	key, _ := root.Val("key").(string)
	f := pluginListsData{Key: key, Lists: map[string]pluginListEntry{}}
	if lists, ok := jsonx.AsObject(root.Val("lists")); ok {
		for _, p := range lists.Keys() {
			o, ok := jsonx.AsObject(lists.Val(p))
			if !ok {
				continue
			}
			list, ok := o.Val("list").([]any)
			if !ok {
				continue
			}
			// A file an older build wrote holds only {} for each entry:
			// those answers are lost, so they are not kept.
			if emptyObjects(list) {
				continue
			}
			n, _ := o.Val("count").(float64)
			f.Lists[p] = pluginListEntry{List: list, Count: int(n)}
		}
	}
	return f, true
}

func emptyObjects(list []any) bool {
	if len(list) == 0 {
		return false
	}
	for _, v := range list {
		o, ok := jsonx.AsObject(v)
		if !ok || o.Len() != 0 {
			return false
		}
	}
	return true
}

// Get is path's kept answer, when the key still holds.
func (c *pluginListCache) Get(ctx context.Context, path string) ([]any, int, bool) {
	k := c.key(ctx)
	if k == "" {
		return nil, 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	e, ok := c.file.Lists[path]
	if !ok || c.file.Key != k || e.List == nil {
		return nil, 0, false
	}
	return e.List, e.Count, true
}

// Put keeps a settled answer under the current key. A key change drops
// the other lists the file held; the Node that is up is asked for them
// again (refresh). The native app reads the provider list every few
// seconds but the model list seldom, so a plugin whose activation writes
// its storage (a token refresh: native.log 0.4.2419, "wake bridge
// PluginModels" two seconds after a park) left the next park with no
// model list, and the first model read woke Node again.
func (c *pluginListCache) Put(ctx context.Context, path string, list []any, count int) {
	k := c.key(ctx)
	again := false
	defer func() {
		if again {
			c.refreshSoon()
		}
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	if k == "" {
		if c.file.Key != "" { // what it held no longer holds
			c.file = pluginListsData{}
			_ = os.Remove(c.path)
		}
		return
	}
	if c.file.Key != k {
		if c.file.Key != "" {
			for other := range c.file.Lists {
				if other != path {
					if c.stale == nil {
						c.stale = map[string]bool{}
					}
					c.stale[other] = true
					again = true
				}
			}
		}
		c.file = pluginListsData{Key: k}
	}
	delete(c.stale, path)
	if c.file.Lists == nil {
		c.file.Lists = map[string]pluginListEntry{}
	}
	c.file.Lists[path] = pluginListEntry{List: list, Count: count}
	b := encodePluginLists(c.file)
	tmp := c.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, c.path)
	}
}

// refreshSoon keeps the lists again once the registry is quiet, while a
// Node runs (asking an idle one would wake it).
func (c *pluginListCache) refreshSoon() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(dormantRefreshDelay, c.refresh)
}

// pluginListNodeUp: a Node runs to ask (asking an idle one would wake it).
var pluginListNodeUp = func(s *Server) bool {
	return s.Child != nil && !s.nodeIdle() && s.Child.Ready()
}

func (c *pluginListCache) refresh() {
	if !pluginListNodeUp(c.s) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if c.key(ctx) == "" {
		return
	}
	c.mu.Lock()
	image := c.stale[pluginImageModelsPath]
	c.mu.Unlock()
	// Each answer is kept when Node gives it settled (nodebridge list).
	_, _ = c.s.Bridge.PluginProviders(ctx)
	_, _ = c.s.Bridge.PluginModels(ctx)
	if image {
		_, _ = c.s.Bridge.ImagePluginModels(ctx)
	}
}

// pluginImageModelsPath is the image model list's path (nodebridge
// ImagePluginModels), asked again only when a key change dropped it.
const pluginImageModelsPath = "/__alma_go/image/plugin-models"
