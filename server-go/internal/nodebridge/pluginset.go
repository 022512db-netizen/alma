package nodebridge

import (
	"io"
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
}

// note records one report of the registry: count providers at (epoch, gen).
func (p *pluginSet) note(epoch string, gen float64, count float64, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if epoch != p.epoch {
		p.epoch, p.gen, p.empty = epoch, gen, false
	} else if gen < p.gen {
		return
	} else if gen > p.gen {
		p.gen, p.empty = gen, false
	}
	if count == 0 {
		p.empty, p.emptyAt = true, now
	} else {
		p.empty = false
	}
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
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}
