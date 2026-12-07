package nodebridge

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// PluginSetPath is where Node tells Go its plugin provider registry
// changed ({epoch, gen, count}), before it tells the windows: Go then
// asks again. Node sends it from the registry's change listener and waits
// for the answer, so a window that refetches /api/providers on that
// broadcast never meets the old answer here.
const PluginSetPath = "/__alma_go/plugin-set-node"

// pluginSetTTL bounds how long an empty registry is believed without a
// fresh answer from Node: a change message that never arrived costs at
// most this long.
const pluginSetTTL = 3 * time.Second

// pluginSet is what Go knows of Node's plugin provider registry. Every
// change bumps Node's gen (epoch names the Node process); an answer or
// a change message for an older gen of the same epoch is stale.
type pluginSet struct {
	mu      sync.Mutex
	epoch   string
	gen     float64
	empty   bool // the registry had no provider at gen
	emptyAt time.Time
	full    bool // the registry had a provider at gen (G1's cross-check)
}

// note records one report of the registry: count providers at (epoch, gen).
func (p *pluginSet) note(epoch string, gen float64, count float64, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if epoch != p.epoch {
		p.epoch, p.gen, p.empty, p.full = epoch, gen, false, false
	} else if gen < p.gen {
		return
	} else if gen > p.gen {
		p.gen, p.empty, p.full = gen, false, false
	}
	if count == 0 {
		p.empty, p.emptyAt, p.full = true, now, false
	} else {
		p.empty, p.full = false, true
	}
}

// nodeFull: Node's last word was a registry with a provider in it.
func (p *pluginSet) nodeFull() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.full
}

// goEmpty (G1) is Go's own "no plugin provider", without asking Node: the
// enabled-plugin set rules every provider out, and Node, if it said
// anything, did not last say it holds one (a provider registered before
// its plugin lost providers:manage stays registered).
func (c *Client) goEmpty(ctx context.Context) bool {
	return c.GoPluginSet != nil && c.GoPluginSet(ctx) && !c.plugins.nodeFull()
}

func (p *pluginSet) knownEmpty(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.empty && now.Sub(p.emptyAt) < pluginSetTTL
}

// noteAnswer records the registry state a plugin list answer carries
// (taken when Node began reading the registry, so never newer than it).
func (p *pluginSet) noteAnswer(o *jsonx.Object) {
	epoch, ok1 := o.Val("epoch").(string)
	gen, ok2 := o.Val("gen").(float64)
	count, ok3 := o.Val("count").(float64)
	if ok1 && ok2 && ok3 && epoch != "" {
		p.note(epoch, gen, count, time.Now())
	}
}

// ServePluginSet answers Node's change message (secret already checked).
func (c *Client) ServePluginSet(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := jsonx.Parse(body)
	o, _ := jsonx.AsObject(v)
	if err != nil || o == nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	epoch, ok1 := o.Val("epoch").(string)
	gen, ok2 := o.Val("gen").(float64)
	count, ok3 := o.Val("count").(float64)
	if !ok1 || !ok2 || !ok3 || epoch == "" {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	c.plugins.note(epoch, gen, count, time.Now())
	if c.PluginSetChanged != nil {
		c.PluginSetChanged() // G46
	}
	if count > 0 && c.GoPluginSet != nil && c.GoPluginSet(r.Context()) {
		log.Printf("[PluginSet] cross-check: Node holds %v plugin provider(s) at gen %v, but no enabled plugin may register one (a permission revoked after registration?)", count, gen)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// PluginsSettledPath (G46) answers once the boot's plugin activation and
// its provider registrations are over.
const PluginsSettledPath = "/__alma_go/plugins-settled"

// PluginsSettled waits for PluginsSettledPath (ctx bounds it).
func (c *Client) PluginsSettled(ctx context.Context) error {
	v, err := c.callWith(ctx, turnHTTP, PluginsSettledPath, jsonx.NewObject())
	if err != nil {
		return err
	}
	if o, _ := jsonx.AsObject(v); o == nil || o.Val("settled") != true {
		return fmt.Errorf("nodebridge: plugins-settled: bad answer")
	}
	return nil
}
