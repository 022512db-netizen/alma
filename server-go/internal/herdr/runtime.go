package herdr

// The HerdrService assembly (index.ts constructor), part one: the hub on
// herdr's and herdr-core's sockets, and what its messages drive. A status
// change marks its pane used and goes to statusChanged, which follows the
// tasks the personal agent handed over (followtask.go), pushes the phone
// an agent that needs the user (alert.go) and tells the running-tasks
// list a followed chat changed; a snapshot tells the phone alert gate
// which panes are there, notes who uses which and updates the Live
// Activity. Followed chats that sit still are checked on every five
// minutes.
//
// The rest of the service's parts (the migration, turn and session
// namers, pane sources) join the listener as they are assembled; until
// then their hooks are nil and HubListenerParts skips them.

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// RuntimeOptions are the HerdrOptions the runtime uses so far, and what a
// test stands in for.
type RuntimeOptions struct {
	// DataDir is the service's folder (<userData>/herdr).
	DataDir string
	// Session is ALMA_HERDR_SESSION: a named herdr session, no herdr-core
	// (tests use one so they never touch the user's real agents).
	Session string
	// Old and Core are the hub's backends; nil builds the real clients
	// (Core only without a Session). NoCore leaves herdr-core out.
	Old, Core Backend
	NoCore    bool
	// Hub is the hub's probe, home and clock.
	Hub HerdrHubOptions

	// OnTaskStopped is options.onTaskStopped (nil: tasks are not followed).
	OnTaskStopped func(TaskStop)
	// OnFollowedChange is options.onFollowedChange.
	OnFollowedChange func()
	// OnAgentNeedsYou is options.onAgentNeedsYou (nil: no pushes).
	OnAgentNeedsYou func(AgentAlert)
	// OnLiveActivity is options.onLiveActivity.
	OnLiveActivity func(push *jsonx.Object)
	// Muted is mutes.has(workspace, tab).
	Muted func(workspaceID, tabID string) bool
	// Checkpoints is the worktrees' checkpoints (nil: none).
	Checkpoints *Checkpoints

	// Items, ReadScreen and SendRetry are a followed chat's transcript, its
	// screen and its "继续" (TaskFollowOptions); ReadScreen also reads what
	// a blocked agent asks (AgentStatusOptions). nil: not read, not sent.
	Items      func(paneID string) ([]any, bool)
	ReadScreen func(paneID string) (string, error)
	SendRetry  func(paneID string) error

	// Now is Date.now (nil: the clock); After is setTimeout and gives back
	// its clearTimeout (nil: time.AfterFunc); Every is setInterval (nil: a
	// ticker); Getenv is process.env (nil: os.Getenv); Home is the home
	// folder (nil: os.UserHomeDir).
	Now    func() float64
	After  func(ms float64, f func()) (cancel func())
	Every  func(ms float64, f func()) (stop func())
	Getenv func(string) string
	Home   string
}

// Runtime is the assembled service's running part.
type Runtime struct {
	Hub         *HerdrHub
	Use         *PaneUse
	PhoneAlerts *PhoneAlertGate
	Watches     *TaskWatches
	Retries     *TransportRetries
	Follow      *TaskFollow
	Status      *AgentStatus
	Activity    *LiveActivity
	Listener    *HubListener

	o             RuntimeOptions
	hasCore       bool
	phoneSeenFile string
	phoneSeen     atomic.Bool

	mu      sync.Mutex
	leave   func()
	stopTck []func()
	started bool
}

// CoreBackend is herdr-core as the hub reads it: the client's socket and
// events, the source's snapshot (hub.ts read(core.client, ..., core.snapshot)).
type CoreBackend struct {
	Client *CoreClient
	Source *CoreSource
}

func (b CoreBackend) Socket() string     { return b.Client.Socket() }
func (b CoreBackend) SetSocket(s string) { b.Client.SetSocket(s) }
func (b CoreBackend) Sockets() []string  { return b.Client.Sockets() }
func (b CoreBackend) Snapshot(context.Context) (*jsonx.Object, error) {
	return b.Source.Snapshot()
}
func (b CoreBackend) Subscribe(onEvent func(string, *jsonx.Object), onClose func(error)) func() {
	return b.Client.Subscribe(onEvent, onClose)
}

// NewRuntime assembles the parts; Start starts the hub.
func NewRuntime(o RuntimeOptions) *Runtime {
	r := &Runtime{o: o}
	if r.o.Now == nil {
		r.o.Now = func() float64 { return float64(time.Now().UnixMilli()) }
	}
	if r.o.After == nil {
		r.o.After = func(ms float64, f func()) func() {
			t := time.AfterFunc(time.Duration(ms*float64(time.Millisecond)), f)
			return func() { t.Stop() }
		}
	}
	if r.o.Every == nil {
		r.o.Every = every
	}
	if r.o.Getenv == nil {
		r.o.Getenv = os.Getenv
	}
	if r.o.Home == "" {
		r.o.Home, _ = os.UserHomeDir()
	}
	old, core := o.Old, o.Core
	if old == nil {
		var socks []string
		if o.Session != "" {
			socks = []string{herdrSocketPath(o.Session, r.o.Getenv, r.o.Home, runtime.GOOS)}
		} else {
			socks = herdrSocketCandidates(r.o.Getenv, r.o.Home, runtime.GOOS)
		}
		old = NewOldClient(func() []string { return socks }, "")
	}
	if core == nil && o.Session == "" && !o.NoCore {
		socks := coreSocketCandidates(r.o.Getenv, r.o.Home, runtime.GOOS)
		client := NewCoreClient(func() []string { return socks }, "")
		src := NewCoreSource(client, CoreSourceOptions{Home: r.o.Home, MirrorDir: filepath.Join(o.DataDir, "machines")})
		core = CoreBackend{Client: client, Source: src}
	}
	r.hasCore = core != nil
	r.Hub = NewHerdrHub(old, core, o.Hub)

	r.Use = &PaneUse{Now: r.o.Now}
	r.PhoneAlerts = &PhoneAlertGate{}
	r.phoneSeenFile = filepath.Join(o.DataDir, "phone-seen")
	r.phoneSeen.Store(fileExists(r.phoneSeenFile))
	r.Retries = &TransportRetries{}
	r.Activity = NewLiveActivity(LiveActivityOptions{
		File: filepath.Join(o.DataDir, "live-activity.json"),
		Send: func(push *jsonx.Object) {
			if o.OnLiveActivity != nil {
				o.OnLiveActivity(push)
			}
		},
		Now:   r.o.Now,
		After: r.o.After,
	})
	watchFile := ""
	if o.OnTaskStopped != nil {
		watchFile = filepath.Join(o.DataDir, "task-watches.json")
	}
	// The watches tell the status of a change through followedChanged,
	// and the status is built after them: the hook looks it up when called.
	r.Watches = NewTaskWatches(watchFile, r.o.Now, func() {
		if r.Status != nil {
			r.Status.FollowedChanged()
		}
	})
	r.Follow = NewTaskFollow(TaskFollowOptions{
		Watches:     r.Watches,
		Retries:     r.Retries,
		OnStop:      o.OnTaskStopped,
		Snapshot:    r.snapshot,
		Online:      r.Hub.Online,
		PaneSession: r.PaneSession,
		Items:       o.Items,
		ReadScreen:  o.ReadScreen,
		SendRetry:   o.SendRetry,
		DataDir:     o.DataDir,
		Now:         r.o.Now,
		After:       r.o.After,
	})
	r.Status = NewAgentStatus(AgentStatusOptions{
		Watched:          func(id string) bool { return r.Watches.Get(id) != nil },
		OnFollowedChange: o.OnFollowedChange,
		FollowTask:       r.Follow.Follow,
		PhoneAlerts:      r.PhoneAlerts,
		PhoneSeen:        r.phoneSeen.Load,
		OnAgentNeedsYou:  o.OnAgentNeedsYou,
		Muted:            o.Muted,
		Snapshot:         r.snapshot,
		PaneSession:      r.PaneSession,
		ReadScreen:       o.ReadScreen,
		Remote:           func(id string) bool { return CoreRemoteAddress(r.hasCore, id) != "" },
		Checkpoints:      o.Checkpoints,
		Now:              r.o.Now,
		After:            func(ms float64, f func()) { r.o.After(ms, f) },
	})
	parts := HubListenerParts{Use: r.Use, Status: r.Status, PhoneAlerts: r.PhoneAlerts, Activity: r.Activity, Now: r.o.Now}
	r.Listener = NewHubListener(parts.Handle)
	return r
}

// every is setInterval on a ticker.
func every(ms float64, f func()) func() {
	t := time.NewTicker(time.Duration(ms * float64(time.Millisecond)))
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-t.C:
				f()
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { t.Stop(); close(done) }) }
}

// Start joins the hub, starts it, and checks on followed chats every five
// minutes when tasks are followed. A second Start does nothing.
func (r *Runtime) Start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return
	}
	r.started = true
	_, r.leave = r.Hub.Join(r.Listener.Listen)
	r.Hub.Start()
	if r.o.OnTaskStopped != nil {
		r.stopTck = append(r.stopTck, r.o.Every(5*60_000, r.Follow.CheckIdle))
	}
}

// Stop stops the hub and the checks, and lets the messages queued so far
// be handled.
func (r *Runtime) Stop() {
	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return
	}
	r.started = false
	leave, stops := r.leave, r.stopTck
	r.leave, r.stopTck = nil, nil
	r.mu.Unlock()
	for _, s := range stops {
		s()
	}
	if leave != nil {
		leave()
	}
	r.Hub.Stop()
	r.Listener.Wait()
}

// snapshot is hub.currentSnapshot(), a nil any for none.
func (r *Runtime) snapshot() any {
	if s := r.Hub.CurrentSnapshot(); s != nil {
		return s
	}
	return nil
}

// PaneSession is paneSession: the pane in the current snapshot, or nil.
func (r *Runtime) PaneSession(paneID string) *jsonx.Object {
	for _, v := range asAnyList(ccGet(r.snapshot(), "panes")) {
		if p := objOf(v); p != nil && jsSame(p.Val("pane_id"), paneID) {
			return p
		}
	}
	return nil
}

// Followed is followed(): the chats the personal agent follows, as the
// running-tasks list shows them (none while herdr is down).
func (r *Runtime) Followed() ([]*jsonx.Object, error) {
	return FollowedChats(r.Watches.All(), r.snapshot(), r.Hub.Online())
}

// MarkPhoneSeen is markPhoneSeen: the phone opened the agents screen, and
// from then on agents that need the user are pushed. The flag is kept in
// phone-seen; unwritable, it lasts this run.
func (r *Runtime) MarkPhoneSeen() {
	if r.phoneSeen.Swap(true) {
		return
	}
	if err := os.MkdirAll(r.o.DataDir, 0o755); err == nil {
		_ = os.WriteFile(r.phoneSeenFile, []byte(time.Now().UTC().Format("2006-01-02T15:04:05.000Z")), 0o644)
	}
}
