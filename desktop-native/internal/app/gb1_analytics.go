package app

// Origin's analytics events (src/hooks/useAnalytics.ts AnalyticsEvents and
// the posthog.capture calls), wired into the native app.
//
//   - $pageview: PostHogPageView on every main-router location change
//     ($current_url = the route, /chat/<id>), and the settings, livecoding,
//     prompt-app-runner and quick-chat windows' mounts.
//   - $opt_in: PostHogPageView's opt_in_capturing.
//   - thread_created, message_sent, generation_completed: newChatThreads.ts.
//   - thread_messages_vanish_guard_triggered, thread_loading_watchdog_
//     triggered: ChatLayout.tsx's guards.
//   - memory_*, provider_*, prompt_app_*, quick_chat_opened: the pages.

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"weak"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// gb1MainApp is the main window's App (Gb1Start).
var gb1MainApp atomic.Pointer[App]

// gb1Win is per window: its fixed route (child windows) or the main
// window's current one, and its $window_id.
type gb1Win struct {
	url      atomic.Value // string
	windowID string
}

// gb1Wins maps an App, its api.Client and its api.Socket (weakly: a closed
// window's App is not kept alive) to its *gb1Win / owner.
var (
	gb1Wins   sync.Map // weak.Pointer[App] → *gb1Win
	gb1Owners sync.Map // weak.Pointer[api.Client] | weak.Pointer[api.Socket] → weak.Pointer[App]
	gb1Hooks  sync.Once
)

func gb1WinOf(a *App) *gb1Win {
	if a == nil {
		return nil
	}
	k := weak.Make(a)
	if w, ok := gb1Wins.Load(k); ok {
		return w.(*gb1Win)
	}
	w, _ := gb1Wins.LoadOrStore(k, &gb1Win{windowID: gb1UUIDv7()})
	return w.(*gb1Win)
}

func (w *gb1Win) route() string {
	if w == nil {
		return ""
	}
	s, _ := w.url.Load().(string)
	return s
}

// gb1Bind records whose window a client and socket are (App.Connect).
func gb1Bind(a *App, c *api.Client, s *api.Socket) {
	wa := weak.Make(a)
	gb1Owners.Store(weak.Make(c), wa)
	gb1Owners.Store(weak.Make(s), wa)
	if c != nil && !c.Remote {
		gb1WakeClient.Store(c) // gb1_nodewakes.go
	}
}

func gb1OwnerOf(k any) *App {
	if v, ok := gb1Owners.Load(k); ok {
		return v.(weak.Pointer[App]).Value()
	}
	return nil
}

func gb1InstallHooks() {
	gb1Hooks.Do(func() {
		api.Gb1OnSend = func(s *api.Socket, typ string, data any) {
			if typ == "generate_response" {
				gb1MessageSent(gb1OwnerOf(weak.Make(s)), data)
			}
		}
		api.Gb1OnThreadCreated = func(c *api.Client, body map[string]any, t *api.Thread) {
			gb1ThreadCreated(gb1OwnerOf(weak.Make(c)), body, t)
		}
	})
}

// gb1CaptureFrom captures from a's window (nil: the main one).
func gb1CaptureFrom(a *App, event string, props map[string]any, url string) {
	p := gb1PHGet()
	if p == nil {
		return
	}
	if a == nil {
		a = gb1MainApp.Load()
	}
	w := gb1WinOf(a)
	if url == "" {
		url = w.route()
	}
	id := ""
	if w != nil {
		id = w.windowID
	}
	p.capture(event, props, url, id)
}

// gb1SettingsEvents come from the settings window.
var gb1SettingsEvents = map[string]bool{
	"memory_settings_viewed": true, "memory_searched": true, "memory_added": true,
	"memory_embedding_rebuild_clicked": true, "provider_builtin_activated": true,
	"provider_custom_added": true,
}

// gb1Track is useAnalytics().track.
func (a *App) gb1Track(event string, props map[string]any) {
	url := ""
	if gb1SettingsEvents[event] {
		url = "/settings"
	}
	gb1CaptureFrom(a, event, props, url)
}

// gb1Pageview is the separate windows' mount pageviews (settings.tsx,
// livecoding.tsx).
func (a *App) gb1Pageview(path string) {
	gb1CaptureFrom(a, "$pageview", map[string]any{"$current_url": path}, path)
}

// ---- settings: the analytics preference ----

func (a *App) gb1OnSettings(tree map[string]any) {
	if gb1MainApp.Load() != a {
		return
	}
	p := gb1PHGet()
	if p == nil {
		return
	}
	on := true
	if g, ok := tree["general"].(map[string]any); ok {
		if v, ok := g["analyticsEnabled"].(bool); ok && !v {
			on = false
		}
	}
	w := gb1WinOf(a)
	p.setConsent(on, w.route(), w.windowID)
}

// ---- the main router: $pageview and the loading watchdog ----

// gb1Frame runs every frame of a window's view: keeps the loading watchdog
// armed on every App (primary, secondary windows, remote computers) and
// sends PostHog $pageview events for the main window.
func (a *App) gb1Frame() {
	g := &a.gb1
	r := a.cvRoute()
	if g.seen && r == g.route {
		return
	}
	g.seen, g.route = true, r
	if gb1MainApp.Load() == a {
		path := gb1Path(r)
		gb1WinOf(a).url.Store(path)
		gb1CaptureFrom(a, "$pageview", map[string]any{"$current_url": path}, path)
	}
	a.gb1Watch(r)
}

// gb1Path is the HashRouter location of a cvRoute value.
func gb1Path(r string) string {
	switch {
	case r == "":
		return "/"
	case strings.HasPrefix(r, "/"):
		return r
	default:
		return "/chat/" + r
	}
}

// gb1State is an App's route-analytics and loading-watchdog state (App.gb1).
type gb1State struct {
	seen       bool
	route      string
	watch      int // the watchdog's generation; a route change bumps it
	watchTimer atomic.Pointer[time.Timer]
}

// gb1StopTimer cancels any pending loading-watchdog timer for a.
func (a *App) gb1StopTimer() {
	if old := a.gb1.watchTimer.Swap(nil); old != nil {
		old.Stop()
	}
}

// gb1WatchEvery is ChatLayout's LOADING WATCHDOG interval: the first check;
// later ones back off (gb1WatchDelay) up to gb1WatchMax apart.
var (
	gb1WatchEvery = 4 * time.Second
	gb1WatchMax   = 30 * time.Second
	// gb1WatchGiveUp: past this with no thread, the watchdog stops and the
	// pane says so, with Retry — it no longer spins forever.
	gb1WatchGiveUp = 2 * time.Minute
)

// gb1WatchDelay is the wait before check n (1-based): 4s, 8s, 16s, 30s, 30s…
func gb1WatchDelay(n int) time.Duration {
	d := gb1WatchEvery
	for i := 1; i < n && d < gb1WatchMax; i++ {
		d *= 2
	}
	return min(d, gb1WatchMax)
}

// gb1Watch arms ChatLayout's loading watchdog for a thread route: while the
// thread has no state, capture thread_loading_watchdog_triggered and force a
// stamped refetch (fetchThread goes through the ledger). A fetch still in
// flight is waited for, not doubled: a large thread can take the server
// longer than 4s, and a refetch every 4s on top of it piled requests onto a
// busy server until nothing loaded (one user: 222 attempts in 15 minutes).
// Checks back off, and after gb1WatchGiveUp the pane shows why with Retry.
func (a *App) gb1Watch(r string) {
	a.gb1.watch++
	a.gb1StopTimer()
	if r == "" || strings.HasPrefix(r, "/") {
		return
	}
	if a.ctx != nil && a.ctx.Err() != nil {
		return
	}
	gen, id, attempt, n := a.gb1.watch, r, 0, 0
	start := time.Now()
	if ts := a.states[id]; ts != nil {
		ts.slow, ts.gaveUp = false, false
	}
	var tick func()
	schedule := func(d time.Duration) {
		if a.ctx != nil && a.ctx.Err() != nil {
			return
		}
		t := time.AfterFunc(d, tick)
		if old := a.gb1.watchTimer.Swap(t); old != nil {
			old.Stop()
		}
		if a.ctx != nil && a.ctx.Err() != nil {
			a.gb1StopTimer()
		}
	}
	tick = func() {
		if a.ctx != nil && a.ctx.Err() != nil {
			return
		}
		a.update(func() {
			if (a.ctx != nil && a.ctx.Err() != nil) || a.gb1.watch != gen || a.current != id || a.goneThreads[id] {
				return
			}
			ts := a.states[id]
			if ts != nil && ts.data != nil && (len(ts.data.Messages) > 0 || ts.err == "") {
				return
			}
			if ts != nil {
				ts.slow = true
				if time.Since(start) >= gb1WatchGiveUp {
					ts.gaveUp = true
					return
				}
			}
			if a.connected && a.client != nil && (ts == nil || ts.fetching == 0) {
				attempt++
				gb1CaptureFrom(a, "thread_loading_watchdog_triggered", map[string]any{"threadId": id, "attempt": attempt}, "")
				a.fetchThread(id)
			}
			n++
			schedule(gb1WatchDelay(n + 1))
		})
	}
	n++
	schedule(gb1WatchDelay(n))
}

// ---- thread events (newChatThreads.ts) ----

// gb1GenCompleted is generation_completed; the main window's socket only
// (origin counts it once per open window).
func (a *App) gb1GenCompleted(ev api.Event) {
	if gb1MainApp.Load() != a || gb1PHGet() == nil {
		return
	}
	var d struct {
		ThreadID       string   `json:"threadId"`
		ProviderID     *string  `json:"providerId"`
		Model          *string  `json:"model"`
		ToolCallsCount *float64 `json:"toolCallsCount"`
		DurationMs     *float64 `json:"durationMs"`
		Usage          *struct {
			InputTokens       *float64 `json:"inputTokens"`
			OutputTokens      *float64 `json:"outputTokens"`
			TotalTokens       *float64 `json:"totalTokens"`
			ReasoningTokens   *float64 `json:"reasoningTokens"`
			CachedInputTokens *float64 `json:"cachedInputTokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(ev.Data, &d) != nil {
		return
	}
	props := map[string]any{"thread_id": d.ThreadID}
	put := func(k string, v any) {
		switch x := v.(type) {
		case *string:
			if x != nil {
				props[k] = *x
			}
		case *float64:
			if x != nil {
				props[k] = *x
			}
		}
	}
	put("provider_name", d.ProviderID)
	put("model_name", d.Model)
	if u := d.Usage; u != nil {
		put("input_tokens", u.InputTokens)
		put("output_tokens", u.OutputTokens)
		put("total_tokens", u.TotalTokens)
		put("reasoning_tokens", u.ReasoningTokens)
		put("cached_input_tokens", u.CachedInputTokens)
	}
	put("tool_calls_count", d.ToolCallsCount)
	put("duration_ms", d.DurationMs)
	gb1CaptureFrom(a, "generation_completed", props, "")
}

// gb1ThreadCreated is chatThreadManager.createThread's thread_created.
func gb1ThreadCreated(a *App, body map[string]any, t *api.Thread) {
	if gb1PHGet() == nil || t == nil {
		return
	}
	model, _ := body["model"].(string)
	art, _ := body["enableArtifacts"].(bool)
	gb1CaptureFrom(a, "thread_created", map[string]any{
		"thread_id": t.ID, "has_model": model != "", "enable_artifacts": art,
	}, "")
}

// gb1SendPayload is the part of a generate_response frame message_sent reads.
type gb1SendPayload struct {
	ThreadID    string  `json:"threadId"`
	Model       *string `json:"model"`
	Tools       []any   `json:"tools"`
	Effort      *string `json:"reasoningEffort"`
	FromQuick   bool    `json:"fromQuickChat"`
	UserMessage *struct {
		Role  string `json:"role"`
		Parts []struct {
			Type string  `json:"type"`
			Text *string `json:"text"`
		} `json:"parts"`
	} `json:"userMessage"`
}

// gb1MessageSentProps is message_sent's properties, or nil when the frame
// carries no new user message (retries, regenerations).
func gb1MessageSentProps(data any) map[string]any {
	b, err := json.Marshal(data)
	if err != nil {
		return nil
	}
	var d gb1SendPayload
	if json.Unmarshal(b, &d) != nil || d.UserMessage == nil || d.UserMessage.Role != "user" {
		return nil
	}
	n, att := 0, false
	for _, p := range d.UserMessage.Parts {
		if p.Type != "text" {
			att = true
			continue
		}
		if p.Text != nil {
			for _, r := range *p.Text { // JS length: UTF-16 units
				n += utf16.RuneLen(r)
			}
		}
	}
	props := map[string]any{
		"thread_id":           d.ThreadID,
		"has_attachments":     att,
		"text_length":         n,
		"enabled_tools_count": len(d.Tools),
		"from_quickchat":      d.FromQuick,
	}
	if d.Effort != nil {
		props["reasoning_effort"] = *d.Effort
	}
	if d.Model != nil {
		parts := strings.Split(*d.Model, ":") // const [providerName, modelName] = model.split(':')
		props["provider_name"] = parts[0]
		if len(parts) > 1 {
			props["model_name"] = parts[1]
		}
	}
	return props
}

func gb1MessageSent(a *App, data any) {
	p := gb1PHGet()
	if p == nil {
		return
	}
	p.mu.Lock()
	off := p.consent == gb1Off
	p.mu.Unlock()
	if off {
		return
	}
	if props := gb1MessageSentProps(data); props != nil {
		gb1CaptureFrom(a, "message_sent", props, "")
	}
}

// gb1VanishGuard is ChatLayout's VanishGuard capture.
func (a *App) gb1VanishGuard(threadID string, lost []api.Message) {
	roles := make([]string, len(lost))
	for i := range lost {
		roles[i] = lost[i].Role()
	}
	gb1CaptureFrom(a, "thread_messages_vanish_guard_triggered", map[string]any{
		"thread_id": threadID, "lost_count": len(lost), "lost_roles": strings.Join(roles, ","),
	}, "")
}

// ---- windows ----

// gb1QcOpened is QuickChat.tsx's quick_chat_opened and the /quick-chat
// location's $pageview, from the new Quick Chat window.
func (a *App) gb1QcOpened(child *App) {
	gb1WinOf(child).url.Store("/quick-chat")
	gb1CaptureFrom(child, "$pageview", map[string]any{"$current_url": "/quick-chat"}, "/quick-chat")
	gb1CaptureFrom(child, "quick_chat_opened", nil, "")
}

// gb1Opened is PromptAppRunnerContent's prompt_app_runner_opened (and the
// runner window's /prompt-app-runner $pageview).
func (r *qwPaRunner) gb1Opened() {
	gb1WinOf(r.child).url.Store("/prompt-app-runner")
	gb1CaptureFrom(r.child, "$pageview", map[string]any{"$current_url": "/prompt-app-runner"}, "/prompt-app-runner")
	r.gb1Track("prompt_app_runner_opened")
}

func (r *qwPaRunner) gb1Track(event string) {
	if r.app == nil {
		return
	}
	gb1CaptureFrom(r.child, event, map[string]any{"promptAppId": r.app.ID, "promptAppName": r.app.Name}, "")
}

// ---- settings pages ----

// gb1ProvPatched is handleProviderToggle's provider_builtin_activated.
func (a *App) gb1ProvPatched(st *provState, id string, patch map[string]any) {
	if on, _ := patch["enabled"].(bool); !on {
		return
	}
	if p := st.byID(id); p != nil && p.Type != "custom" {
		a.gb1Track("provider_builtin_activated", map[string]any{"provider_id": id, "provider_type": p.Type})
	}
}
