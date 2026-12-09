package herdr

// Which herdr-core each terminal lives on (core-ids.ts): several computers
// whose hc's are connected to each other each list every terminal of the
// mesh, under their own name for the other computer. Each pane is sent with
// the permanent id of the core it lives on (`machine_id`), so a phone
// paired with both reads the two rows as one terminal.

import (
	"math"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// CoreIds is what hello and machine.list say: this computer's core (Self,
// "" while unknown) and the other machines' cores, by this core's name for
// each.
type CoreIds struct {
	Self     string
	Machines map[string]string
}

// ReadCoreIds is readCoreIds; either answer may be missing (nil: an older
// hc, a failed ask).
func ReadCoreIds(hello, listed any) CoreIds {
	out := CoreIds{Machines: map[string]string{}}
	if id, ok := routeField(hello, "core", "id").(string); ok {
		out.Self = id
	}
	for _, m := range asAnyList(routeField(listed, "machines")) {
		mo := objOf(m)
		if mo == nil {
			continue
		}
		name, _ := mo.Val("name").(string)
		id, _ := mo.Val("id").(string)
		if name != "" && id != "" {
			out.Machines[name] = id
		}
	}
	return out
}

// MachineIDOf is machineIdOf: the core an address (t7, box/t7) lives on;
// "" while unknown.
func MachineIDOf(address string, ids CoreIds) string {
	if name := MachineOf(address); name != "" {
		return ids.Machines[name]
	}
	return ids.Self
}

// MeshOf is core-ids.ts meshOf: a terminal as one key across the
// computers of a mesh (`core|t7`, as the phone reads its pane), and whether
// it lives on this computer; ok false while its core is unknown.
func MeshOf(address, core string) (key string, own bool, ok bool) {
	if core == "" {
		return "", false, false
	}
	name := MachineOf(address)
	if name == "" {
		return core + "|" + address, true, true
	}
	return core + "|" + address[len(name)+1:], false, true
}

func sameCoreIds(a, b CoreIds) bool {
	if a.Self != b.Self || len(a.Machines) != len(b.Machines) {
		return false
	}
	for k, v := range a.Machines {
		if w, ok := b.Machines[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// How often the ids are asked again once known, and while one is missing.
const (
	coreIdsKnownMS   = 60_000
	coreIdsMissingMS = 10_000
)

// HerdrCoreIds is the ids, asked of hc in the background: reading one never
// waits, and a change is reported (changed) so the snapshot is sent again
// with it.
type HerdrCoreIds struct {
	call    func(method string, params any, timeout time.Duration) (any, error)
	changed func()
	// Now is Date.now (nil: the clock); Spawn runs an ask (nil: a goroutine).
	Now   func() float64
	Spawn func(func())

	mu      sync.Mutex
	ids     CoreIds
	askedAt float64
	asking  chan struct{}
}

// NewHerdrCoreIds asks through call; changed (may be nil) hears of a change.
func NewHerdrCoreIds(call func(method string, params any, timeout time.Duration) (any, error), changed func()) *HerdrCoreIds {
	return &HerdrCoreIds{call: call, changed: changed, askedAt: math.Inf(-1), ids: CoreIds{Machines: map[string]string{}}}
}

func (c *HerdrCoreIds) now() float64 {
	if c.Now != nil {
		return c.Now()
	}
	return sleepNowMS()
}

// Of is of(): the core address lives on, as last read; asks again when due.
func (c *HerdrCoreIds) Of(address string) string {
	c.mu.Lock()
	id := MachineIDOf(address, c.ids)
	every := float64(coreIdsMissingMS)
	if id != "" {
		every = coreIdsKnownMS
	}
	due := c.asking == nil && c.now()-c.askedAt >= every
	c.mu.Unlock()
	if due {
		c.start()
	}
	return id
}

// Refresh asks again (or joins the ask under way) and waits for it.
func (c *HerdrCoreIds) Refresh() { <-c.start() }

func (c *HerdrCoreIds) start() chan struct{} {
	c.mu.Lock()
	if d := c.asking; d != nil {
		c.mu.Unlock()
		return d
	}
	c.askedAt = c.now()
	d := make(chan struct{})
	c.asking = d
	c.mu.Unlock()
	if c.Spawn != nil {
		c.Spawn(func() { c.ask(d) })
	} else {
		go c.ask(d)
	}
	return d
}

func (c *HerdrCoreIds) ask(done chan struct{}) {
	defer func() {
		c.mu.Lock()
		c.asking = nil
		c.mu.Unlock()
		close(done)
	}()
	answer := func(method string) any {
		r, err := c.call(method, jsonx.NewObject(), 5*time.Second)
		if err != nil {
			return nil
		}
		return r
	}
	hello := answer("hello")
	listed := answer("machine.list")
	read := ReadCoreIds(hello, listed)
	c.mu.Lock()
	// A failed ask keeps what was known.
	next := CoreIds{Self: read.Self, Machines: read.Machines}
	if next.Self == "" {
		next.Self = c.ids.Self
	}
	if !jsonx.Truthy(listed) {
		next.Machines = c.ids.Machines
	}
	changed := !sameCoreIds(next, c.ids)
	if changed {
		c.ids = next
	}
	c.mu.Unlock()
	if changed && c.changed != nil {
		c.changed()
	}
}
