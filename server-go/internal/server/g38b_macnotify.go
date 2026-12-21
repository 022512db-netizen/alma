package server

// G38b: the desktop notification watcher (macOS Notification Center /
// startNotificationWatcher in electron/server.ts, and Linux session D-Bus
// monitoring via linuxnotify) runs in Go, so routing system notifications to
// the personal agent never keeps Node up. Node is told by
// ALMA_GO_MAC_NOTIFICATIONS=1 and starts none; ALMA_NODE_MAC_NOTIFICATIONS=1
// keeps the macOS watcher in Node, and ALMA_NO_LINUX_NOTIFICATIONS=1 disables
// the Linux watcher.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/linuxnotify"
	"github.com/yetone/alma/server-go/internal/macnotify"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

const macNotifyEnv = "ALMA_GO_MAC_NOTIFICATIONS"

// desktopNotifyWatcher is the platform desktop notification watcher Go runs
// (macnotify.Watcher on macOS, linuxnotify.Watcher on Linux).
type desktopNotifyWatcher interface {
	Run(ctx context.Context)
	Poll()
	Info() *jsonx.Object
}

// macNotifyGoOn: Go runs the desktop notification watcher (macOS or Linux,
// with personal routes served in Go).
func macNotifyGoOn(reg *router.Registry) bool {
	if reg == nil || !reg.Enabled(personal.Group) {
		return false
	}
	switch personalGOOS {
	case "darwin":
		return os.Getenv("ALMA_NODE_MAC_NOTIFICATIONS") != "1"
	case "linux":
		return os.Getenv("ALMA_NO_LINUX_NOTIFICATIONS") != "1"
	default:
		return false
	}
}

// macNotifyChildEnv tells Node whether Go runs the watcher.
func macNotifyChildEnv(env []string, on bool) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, macNotifyEnv+"=") {
			out = append(out, kv)
		}
	}
	if on {
		out = append(out, macNotifyEnv+"=1")
	}
	return out
}

// macNotify is the watcher and the agent it last told about it.
type macNotify struct {
	mu      sync.Mutex
	w       desktopNotifyWatcher
	told    *personal.Agent
	lastKey string
}

// notifySeenFile keeps the apps (and chats) the watcher has seen, so the
// settings list is still there after a restart (Discord: tangcuyu).
func notifySeenFile() string {
	return filepath.Join(userConfigDir("personal"), "notification-apps.json")
}

// newMacNotify is startNotificationWatcher's watcher, on whichever agent
// the service holds (Node's start or Go's lazy attach).
func (s *Server) newMacNotify(ctx context.Context) *macnotify.Watcher {
	w := &macnotify.Watcher{
		WorkDir:  filepath.Join(os.TempDir(), "alma-notifications"),
		Reader:   macnotify.SQLiteReader(store.Open),
		GOOS:     personalGOOS,
		SeenFile: notifySeenFile(),
	}
	w.Enabled = func() bool {
		a := s.Personal.Current()
		s.macNotifyTell(a, w, false)
		return a != nil && a.Settings().Routing.Notifications && a.MainThreadID(ctx) != ""
	}
	w.Muted = func() []string {
		if a := s.Personal.Current(); a != nil {
			return a.Settings().Routing.MutedApps
		}
		return nil
	}
	publish := func() { s.macNotifyTell(s.Personal.Current(), w, true) }
	w.OnStatus = func(string) { publish() }
	w.OnSeen = publish
	w.OnBatch = s.onDesktopNotifyBatch
	return w
}

// newLinuxNotify is the Linux session D-Bus notification watcher, feeding the
// exact same personal agent pipeline as newMacNotify.
func (s *Server) newLinuxNotify(ctx context.Context) *linuxnotify.Watcher {
	w := &linuxnotify.Watcher{
		GOOS:     personalGOOS,
		SeenFile: notifySeenFile(),
	}
	w.Enabled = func() bool {
		a := s.Personal.Current()
		s.macNotifyTell(a, w, false)
		return a != nil && a.Settings().Routing.Notifications && a.MainThreadID(ctx) != ""
	}
	w.Muted = func() []string {
		if a := s.Personal.Current(); a != nil {
			return a.Settings().Routing.MutedApps
		}
		return nil
	}
	publish := func() { s.macNotifyTell(s.Personal.Current(), w, true) }
	w.OnStatus = func(string) { publish() }
	w.OnSeen = publish
	w.OnBatch = s.onDesktopNotifyBatch
	return w
}

func (s *Server) onDesktopNotifyBatch(b macnotify.Batch) {
	a := s.Personal.Current()
	if a == nil {
		return
	}
	r := a.Settings().Routing
	b = macnotify.DropMutedChats(b, r.MutedChats)
	if b = macnotify.FilterBatch(b, r.IgnoreFrom, r.OnlyFrom); len(b.Items) == 0 {
		return
	}
	subject, text, key := macnotify.BatchText(b)
	go func() {
		bctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		a.OnNotifications(bctx, personal.NotificationBatch{BundleID: b.BundleID, App: b.App, Subject: subject, Text: text, ThreadKey: key})
	}()
}

// macNotifyTell is publish(): the agent's {status, platform, error?, apps};
// a newly started agent hears it at once, not at the next change.
func (s *Server) macNotifyTell(a *personal.Agent, w desktopNotifyWatcher, changed bool) {
	if a == nil {
		return
	}
	s.macNotify.mu.Lock()
	fresh := s.macNotify.told != a
	s.macNotify.told = a
	s.macNotify.mu.Unlock()
	if changed || fresh {
		a.SetNotificationInfo(w.Info())
	}
}

// macNotifySyncInfo copies the running watcher's {status, platform, error?, apps}
// onto an ephemeral idle agent (personalIdle) so GET /api/personal immediately
// carries the server's notification platform before any state.json exists.
func (s *Server) macNotifySyncInfo(a *personal.Agent) {
	if a == nil {
		return
	}
	s.macNotify.mu.Lock()
	w := s.macNotify.w
	s.macNotify.mu.Unlock()
	if w != nil {
		a.SetNotificationInfo(w.Info())
	}
}

// macNotifyAttach seeds a newly attached agent with the running watcher's info
// and wakes an event-driven watcher (Linux D-Bus) immediately.
func (s *Server) macNotifyAttach(a *personal.Agent) {
	s.macNotify.mu.Lock()
	w := s.macNotify.w
	s.macNotify.mu.Unlock()
	if w == nil {
		return
	}
	s.macNotifyTell(a, w, false)
	if poker, ok := w.(interface{ Poke() }); ok {
		poker.Poke()
	}
}

// macNotifyStateChanged wakes an event-driven watcher when routing.notifications
// or threadId changes in the personal agent snapshot.
func (s *Server) macNotifyStateChanged(snapshot *jsonx.Object) {
	if snapshot == nil {
		return
	}
	st, _ := jsonx.AsObject(snapshot.Val("settings"))
	if st == nil {
		return
	}
	tid, _ := st.Val("threadId").(string)
	routing, _ := jsonx.AsObject(st.Val("routing"))
	key := tid + "|0"
	if routing != nil && routing.Val("notifications") == true {
		key = tid + "|1"
	}
	s.macNotify.mu.Lock()
	if key == s.macNotify.lastKey {
		s.macNotify.mu.Unlock()
		return
	}
	s.macNotify.lastKey = key
	w := s.macNotify.w
	s.macNotify.mu.Unlock()
	if poker, ok := w.(interface{ Poke() }); ok {
		poker.Poke()
	}
}

// runMacNotify starts the desktop notification watcher when Go owns it.
func (s *Server) runMacNotify(ctx context.Context) {
	if s.Personal == nil || !macNotifyGoOn(s.Registry) {
		return
	}
	var w desktopNotifyWatcher
	switch personalGOOS {
	case "darwin":
		w = s.newMacNotify(ctx)
	case "linux":
		w = s.newLinuxNotify(ctx)
	default:
		return
	}
	s.macNotify.mu.Lock()
	s.macNotify.w = w
	s.macNotify.mu.Unlock()
	w.Run(ctx)
}

// macNotifyPoll is the pollNotifications extra: a pass now, then the
// watcher's {status, platform, error?, apps}; nil before the watcher runs.
func (s *Server) macNotifyPoll(context.Context) *jsonx.Object {
	s.macNotify.mu.Lock()
	w := s.macNotify.w
	s.macNotify.mu.Unlock()
	if w == nil {
		return nil
	}
	w.Poll()
	return w.Info()
}

// openFullDiskAccessPane is the openAccess extra.
func openFullDiskAccessPane(ctx context.Context) error {
	return activity.OpenExternal(ctx, "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles")
}
