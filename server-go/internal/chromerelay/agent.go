package chromerelay

// An agent's side of the extension. From 2.0 the extension keeps every
// agent in a tab group of its own and out of the user's tabs (agent.js); it
// says its version when it connects ({type:"hello"}), and a call that
// carries a session is an agent's. A person's own hand (Remote Browser on
// their phone, a link opened for them) carries none, and acts in the tab
// they picked.
//
// The calls of `alma browser` go through as they are (agent.call). The older
// ones (the routes by selector, the ChromeRelay* tools) run in a view of the
// hub that has the agent's session: For. An extension from before 2.0 knows
// no sessions, and is asked what it always was until it reloads.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// callTimeout is how long an agent's call may take: a wait can be a minute,
// and a long text is typed key by key.
const callTimeout = 150 * time.Second

// Codes of a call that never reached the browser. The CLI and the chat's
// guide (desktop-native) tell them apart by these.
const (
	CodeNotInstalled = "EXTENSION_NOT_INSTALLED" // never seen on this computer
	CodeAway         = "EXTENSION_AWAY"          // seen before, not connected now
	CodeOutdated     = "EXTENSION_OUTDATED"      // connected, from before 2.0
)

// firstOwnTabs is the first version that keeps agents in tabs of their own.
const firstOwnTabs = "2.0.0"

// For is the hub as one agent's session sees it.
func (h *Hub) For(session string) *Hub {
	if session == "" {
		session = "default"
	}
	return &Hub{hubCore: h.hubCore, idPrefix: h.idPrefix, session: session}
}

type sessionKey struct{}

// WithSession is ctx for a turn's tools: they work as the agent of this
// session (the thread's id).
func WithSession(ctx context.Context, session string) context.Context {
	return context.WithValue(ctx, sessionKey{}, session)
}

func sessionOf(ctx context.Context) string {
	s, _ := ctx.Value(sessionKey{}).(string)
	return s
}

// forRequest is For with the session a request says: its body's, else the
// chat's that ran the command (the CLI's X-Alma-Thread-Id).
func (h *Hub) forRequest(r *http.Request, b *jsonx.Object) *Hub {
	s, _ := field(b, "session").(string)
	if s == "" {
		s = r.Header.Get("X-Alma-Thread-Id")
	}
	return h.For(s)
}

// inOwnTabs is whether the extension keeps this session in tabs of its own.
func (h *Hub) inOwnTabs() bool {
	if h.session == "" {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur != nil && h.cur.version != ""
}

// withSession adds the view's session to a request's params (h.mu held).
func (h *Hub) withSession(c *client, method string, params *jsonx.Object) *jsonx.Object {
	if h.session == "" || c.version == "" || !(strings.HasPrefix(method, "tabs.") || strings.HasPrefix(method, "agent.") || method == "cdp.send") {
		return params
	}
	params = params.Clone()
	params.Set("session", h.session)
	return params
}

// agentTab is the tab an agent's call works in for the one it names: that
// one, or a copy of it when it is the user's own, with a note that says so.
// None named is the session's.
func (h *Hub) agentTab(tabID any) (any, string, error) {
	if !h.inOwnTabs() {
		return tabID, "", nil
	}
	p := jsonx.NewObject()
	setDef(p, "tabId", tabID)
	res, err := h.Request("agent.tab", p)
	if err != nil {
		return nil, "", err
	}
	note, _ := get(res, "note").(string)
	return get(res, "tabId"), note, nil
}

// inTab runs an older call in the agent's own tab. Where that isn't the tab
// it named, the answer says which it is and why.
func (h *Hub) inTab(tabID any, fn func(tab any) (*jsonx.Object, error)) (*jsonx.Object, error) {
	tab, note, err := h.agentTab(tabID)
	if err != nil {
		return nil, err
	}
	out, err := fn(tab)
	if err == nil && out != nil && note != "" {
		out.Set("tabId", tab)
		out.Set("tabNote", note)
	}
	return out, err
}

// ---- POST /api/chrome-relay/call ---------------------------------------

// away is how long a call waits for an extension that was there a moment
// ago: Alma restarted, or Chrome put the worker to sleep, and it is back
// within one of its tries.
var (
	awayFor  = 45 * time.Second
	awayWait = 16 * time.Second
	awayPoll = 100 * time.Millisecond
)

// call hands one action to the extension: {tool, args, session} →
// {content: [{type:"text",text} | {type:"image",data,mimeType}], isError?}.
func (h *Hub) call(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	b, ok := reqBody(r, body, over)
	if !ok {
		return httpx.ErrDefer
	}
	tool, _ := field(b, "tool").(string)
	if tool == "" {
		httpx.Error(w, r, http.StatusBadRequest, "tool is required")
		return nil
	}
	refuse := func(code, msg string) error {
		o := jsonx.NewObject()
		o.Set("error", msg)
		o.Set("code", code)
		httpx.JSON(w, r, http.StatusConflict, o)
		return nil
	}
	if !h.waitBack(r.Context()) {
		if h.lastSeen() != nil {
			return refuse(CodeAway, "Alma's browser extension is installed, but its browser isn't open (or the extension is off).")
		}
		return refuse(CodeNotInstalled, "Alma's browser extension isn't installed yet.")
	}
	v := h.forRequest(r, b)
	if !v.inOwnTabs() {
		return refuse(CodeOutdated, "Alma's browser extension is an old version: it has to be reloaded on chrome://extensions once.")
	}
	args, _ := jsonx.AsObject(field(b, "args"))
	if args == nil {
		args = jsonx.NewObject()
	}
	p := jsonx.NewObject()
	p.Set("tool", tool)
	p.Set("args", args)
	res, err := v.request(callTimeout, "agent.call", p)
	if err != nil {
		return fail(w, r, 500, err, "Failed to run "+tool)
	}
	sendJSON(w, r, http.StatusOK, res)
	return nil
}

// waitBack is Connected, after a wait when the extension should be back in a
// moment: one that was here until just now, or that this server, just
// started, hasn't heard yet. One that connected but has not said its version
// is given the moment that takes.
func (h *Hub) waitBack(ctx context.Context) bool {
	h.mu.Lock()
	since := h.goneAt
	h.mu.Unlock()
	soon := h.now().Sub(since) < awayFor && h.lastSeen() != nil
	for end := time.Now().Add(awayWait); ; {
		on := h.Connected()
		h.mu.Lock()
		young := h.cur != nil && h.cur.version == "" && (h.reloading || h.now().Sub(h.cur.since) < helloWait)
		h.mu.Unlock()
		if on && !young {
			return true
		}
		if !on && !soon || time.Now().After(end) {
			return on
		}
		select {
		case <-ctx.Done():
			return h.Connected()
		case <-time.After(awayPoll):
		}
	}
}

// ---- which extension is there --------------------------------------------

// holdFor is how long the copy Alma worked with last has to come back before
// another takes its place. One that waits asks every 15 seconds.
var holdFor = 20 * time.Second

// taken is whether Alma works with another copy of the extension than this
// one, and in which browser. Alma works in one browser at a time: with two
// (or the store's copy beside one added by hand) each new socket would take
// it from the other, over and over. A copy from before 2.1 names no instance
// and is told by its id alone.
func (h *Hub) taken(instance, origin string) (browser string, taken bool) {
	last := h.lastSeen()
	live := h.Connected() // lets go of one that went silent
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.cur; live && c != nil {
		if instance != "" && c.instance != "" {
			return browserName(c.agent), instance != c.instance
		}
		return browserName(c.agent), origin != "" && c.origin != "" && origin != c.origin
	}
	if instance == "" || last == nil || last.Instance == "" || instance == last.Instance {
		return "", false
	}
	return last.Browser, h.now().Sub(h.goneAt) < holdFor
}

// seen is the extension last connected, kept across runs: with none, the
// user has yet to install it; with one, its browser is only closed.
type seen struct {
	Version string `json:"version,omitempty"`
	Browser string `json:"browser,omitempty"`
	// Instance is which copy it was: after a start of either side, the one
	// Alma worked with last gets it back (taken).
	Instance string `json:"instance,omitempty"`
	At       int64  `json:"at"`
}

func (h *Hub) seenFile() string {
	if h.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(h.cfg.DataDir, "browser-extension.json")
}

func (h *Hub) lastSeen() *seen {
	h.seenMu.Lock()
	defer h.seenMu.Unlock()
	if h.seen == nil && !h.seenRead {
		h.seenRead = true
		if p := h.seenFile(); p != "" {
			if b, err := os.ReadFile(p); err == nil {
				var s seen
				if json.Unmarshal(b, &s) == nil && s.At > 0 {
					h.seen = &s
				}
			}
		}
	}
	return h.seen
}

func (h *Hub) saw(version, agent, instance string) {
	s := &seen{Version: version, Browser: browserName(agent), Instance: instance, At: h.now().UnixMilli()}
	h.seenMu.Lock()
	defer h.seenMu.Unlock()
	h.seen, h.seenRead = s, true
	if p := h.seenFile(); p != "" {
		if b, err := json.Marshal(s); err == nil {
			if err := os.WriteFile(p, b, 0o600); err != nil {
				h.cfg.Logf("[ChromeRelay] %v", err)
			}
		}
	}
}

// browserName is the browser a user agent is of (those built on Chrome that
// say so).
func browserName(agent string) string {
	for _, b := range [][2]string{{"Edg/", "Microsoft Edge"}, {"OPR/", "Opera"}, {"Vivaldi/", "Vivaldi"}, {"Chrome/", "Google Chrome"}} {
		if strings.Contains(agent, b[0]) {
			return b[1]
		}
	}
	return ""
}

// helloWait is how long a new socket has to say its version; the first
// version that does says it at once.
var helloWait = 1500 * time.Millisecond

// hello is the extension's first message (h.mu held).
func (h *Hub) hello(c *client, o *jsonx.Object) {
	c.version, _ = o.Val("version").(string)
	c.agent, _ = o.Val("agent").(string)
	h.reloading = false
	go h.greet(c)
}

// settled runs a moment after a socket opened: one that said nothing by then
// is an extension from before 2.0.
func (h *Hub) settled(c *client) {
	time.Sleep(helloWait)
	h.mu.Lock()
	old := h.cur == c && c.version == ""
	h.mu.Unlock()
	if old {
		h.greet(c)
	}
}

// greet notes who is there, and brings an extension that is behind the one
// this Alma carries up to it: its folder first, then the extension, which
// reads itself from there again. Each version is told once, so one loaded
// from another folder isn't asked for ever.
func (h *Hub) greet(c *client) {
	h.mu.Lock()
	version, agent, origin, instance := c.version, c.agent, c.origin, c.instance
	h.mu.Unlock()
	h.saw(version, agent, instance)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h.refreshExtension(ctx)
	stable, err := h.stablePath()
	if err != nil || !older(version, folderVersion(stable)) {
		return
	}
	h.mu.Lock()
	tell := h.cur == c && !h.told[version]
	if tell {
		h.told[version] = true
	}
	h.mu.Unlock()
	if !tell {
		return
	}
	if version != "" {
		_, err = h.Request("ext.reload", nil)
	} else {
		// One from before 2.0 has no way to reload itself. A page of its own
		// does, and an unpacked extension's pages are read from its folder,
		// which has reload.html by now. Only for one loaded from there.
		// Nor where a browser that takes --load-extension (Launch) is installed:
		// it might be that one, which would turn the extension off instead
		// (background.js, reload), and this one can't say. The user is asked.
		if origin != "chrome-extension://"+unpackedID(stable) || h.loadable() != "" {
			return
		}
		p := jsonx.NewObject()
		p.Set("url", origin+"/reload.html")
		p.Set("active", false)
		h.mu.Lock()
		h.reloading = true
		h.mu.Unlock()
		time.AfterFunc(10*time.Second, func() {
			h.mu.Lock()
			h.reloading = false
			h.mu.Unlock()
		})
		_, err = h.Request("tabs.create", p)
	}
	h.cfg.Logf("[ChromeRelay] extension %q told to reload as %s: %v", version, folderVersion(stable), err)
}

// older is whether version a comes before b ("" is before any).
func older(a, b string) bool {
	if b == "" {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) || i < len(y); i++ {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m < n
		}
	}
	return false
}

// about adds to the status what the chat's guide and the settings show of
// the extension.
func (h *Hub) about(o *jsonx.Object) {
	h.mu.Lock()
	c := h.cur
	var version, agent string
	settledIn := false
	if c != nil {
		version, agent = c.version, c.agent
		settledIn = version != "" || h.now().Sub(c.since) >= helloWait && !h.reloading
	}
	h.mu.Unlock()
	if version != "" {
		o.Set("version", version)
		if b := browserName(agent); b != "" {
			o.Set("browser", b)
		}
	}
	if c != nil && settledIn && older(version, firstOwnTabs) {
		o.Set("outdated", true)
	}
	if s := h.lastSeen(); c == nil && s != nil {
		o.Set("seen", true)
		if s.Browser != "" {
			o.Set("browser", s.Browser)
		}
	}
	if h.desktopHere() {
		o.Set("desktop", true)
	}
}
