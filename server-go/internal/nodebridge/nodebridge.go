// Package nodebridge tells the Node server about what the Go server did
// that Node keeps in memory: a settings row the Go server wrote, a phone
// request the Go server answered. The endpoints live under /__alma_go/ in
// electron/server.ts (setupGoBridgeRoutes), exist only when the Go server
// launched Node, and check the per-launch secret both share (sent in
// X-Alma-Go-Secret). The proxy never forwards /__alma_go/ from outside.
package nodebridge

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// SecretHeader carries the per-launch secret.
const SecretHeader = "X-Alma-Go-Secret"

// Client calls the bridge.
type Client struct {
	Addr   func() string // Node's host:port
	Secret string
	HTTP   *http.Client
	// AddrFor (G358) is Addr for a call made with a context: the server
	// reads the deferral's why in it (httpx.WithDeferWhy) into the wake
	// reason when the call starts Node. Nil: Addr.
	AddrFor func(ctx context.Context) string

	// EffectPush (lifecycle endgame F6, refs.go): sends RefsEffect's effect
	// on the threads bridge socket; nil keeps HTTP. Set before serving.
	EffectPush func(ctx context.Context, invalidate *string, typ string, data any) error
	// RTPush (lifecycle endgame F7, threads.go): sends a threads-rt call on
	// the threads bridge socket; nil keeps HTTP. Set before serving.
	RTPush func(ctx context.Context, body *jsonx.Object) (*jsonx.Object, error)
	// Handover (G19 + G7 part 6): with a lazy Node that is waking or up,
	// waits until every WebSocket client Go took while Node was idle gets
	// Node's broadcasts (the server's awaitHandovers); a pushed threads-rt
	// call waits for it first (rtPush). Nil: no wait. Set before serving.
	Handover func(ctx context.Context)

	// GoPluginSet (G1, PLAN.md): Go's own read of the enabled-plugin set
	// — noProviders when it is known that no enabled plugin may register
	// a provider. Nil (or the G1 kill switch, which leaves it unset) asks
	// Node as before. Set before serving.
	GoPluginSet func(ctx context.Context) (noProviders bool)

	// PluginCache (G46): the plugin lists of dormant plugins, answered by
	// a Node that has since gone (Get only while Idle), and kept when Node
	// answers with its plugins settled. Nil: always Node's.
	PluginCache PluginListCache
	// PluginSetChanged (G46) hears Node's plugin provider registry change
	// (PluginSetPath), after it is noted. Set before serving.
	PluginSetChanged func()

	// Idle (G19, lazy Node): no Node child has started yet. The calls that
	// only bring Node's in-memory copies up to date are then no-ops, as a
	// Node that starts later reads the database and files fresh. Nil (or
	// false): every call goes to Node. Set before serving.
	Idle func() bool
	// IdleSettings (G19) gets a settings write made while Idle, in place
	// of SettingsWritten: a section that starts something in Node (a
	// channel bot, the relay) asks for the child there, and the recorder Go
	// stands in for follows its section (G23). Set before serving.
	IdleSettings func(previous, current *jsonx.Object)
	// IdleSync (G7 part 6) gets a thread-sync broadcast made while Idle:
	// Go's /ws/threads hub, which serves its clients alone then, runs
	// what broadcastThreadSync would and fans it out. Nil: dropped (no
	// client can be connected). Set before serving.
	IdleSync func(typ string, data any)

	mu        sync.Mutex
	lastPhone time.Time

	plugins pluginSet
}

// New returns a bridge client.
func New(addr func() string, secret string) *Client {
	return &Client{Addr: addr, Secret: secret, HTTP: &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{Proxy: nil, IdleConnTimeout: 4 * time.Second},
	}}
}

// addrFor is AddrFor(ctx), or Addr() without it.
func (c *Client) addrFor(ctx context.Context) string {
	if c.AddrFor != nil {
		return c.AddrFor(ctx)
	}
	return c.Addr()
}

// idle is c.Idle().
func (c *Client) idle() bool { return c.Idle != nil && c.Idle() }

func (c *Client) post(ctx context.Context, path string, body any) error {
	return c.postBytes(ctx, path, jsonx.Marshal(body))
}

// postBytes is post with the JSON body already encoded.
func (c *Client) postBytes(ctx context.Context, path string, body []byte) error {
	addr := c.addrFor(ctx)
	if addr == "" {
		return fmt.Errorf("nodebridge: Node server is not running")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(SecretHeader, c.Secret)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("nodebridge: %s: HTTP %d %s", path, resp.StatusCode, msg)
	}
	return nil
}

// SettingsWritten runs Node's after-write effects for a settings row the Go
// server saved: caches first (network, shell, auto-download, agent and tool
// state), then restarts of what a changed section drives (channel bots,
// device name, relay, team).
func (c *Client) SettingsWritten(ctx context.Context, previous, current *jsonx.Object) error {
	if c.idle() {
		if c.IdleSettings != nil {
			c.IdleSettings(previous, current)
		}
		return nil
	}
	b := jsonx.NewObject()
	b.Set("previous", previous)
	b.Set("current", current)
	return c.post(ctx, "/__alma_go/settings-written", b)
}

// SettingsReset runs Node's after-reset effects.
func (c *Client) SettingsReset(ctx context.Context) error {
	if c.idle() {
		return nil // the defaults start nothing in Node
	}
	b := jsonx.NewObject()
	b.Set("reset", true)
	return c.post(ctx, "/__alma_go/settings-written", b)
}

// PhoneSeen tells Node a phone talked to the Go server (Remote Access
// presence); fire-and-forget, at most once a second.
func (c *Client) PhoneSeen() {
	if c.idle() {
		return // presence lives in Node's relay, which is not running
	}
	c.mu.Lock()
	if time.Since(c.lastPhone) < time.Second {
		c.mu.Unlock()
		return
	}
	c.lastPhone = time.Now()
	c.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.post(ctx, "/__alma_go/phone-seen", jsonx.NewObject())
	}()
}
