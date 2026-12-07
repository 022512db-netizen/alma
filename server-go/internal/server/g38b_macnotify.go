package server

// G38b: the Mac notification watcher (startNotificationWatcher in
// electron/server.ts) runs in Go, so routing Mac notifications to the
// personal agent no longer keeps Node up. Node is told by
// ALMA_GO_MAC_NOTIFICATIONS=1 and starts none; ALMA_NODE_MAC_NOTIFICATIONS=1
// keeps it in Node.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/macnotify"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/store"
)

const macNotifyEnv = "ALMA_GO_MAC_NOTIFICATIONS"

// macNotifyGoOn: Go runs the watcher (macOS, the personal routes in Go).
func macNotifyGoOn(reg *router.Registry) bool {
	return personalGOOS == "darwin" && reg != nil && reg.Enabled(personal.Group) &&
		os.Getenv("ALMA_NODE_MAC_NOTIFICATIONS") != "1"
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
	mu   sync.Mutex
	w    *macnotify.Watcher
	told *personal.Agent
}

// newMacNotify is startNotificationWatcher's watcher, on whichever agent
// the service holds (Node's start or Go's lazy attach).
func (s *Server) newMacNotify(ctx context.Context) *macnotify.Watcher {
	w := &macnotify.Watcher{
		WorkDir: filepath.Join(os.TempDir(), "alma-notifications"),
		Reader:  macnotify.SQLiteReader(store.Open),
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
	w.OnBatch = func(b macnotify.Batch) {
		a := s.Personal.Current()
		if a == nil {
			return
		}
		subject, text, key := macnotify.BatchText(b)
		go func() {
			bctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			a.OnNotifications(bctx, personal.NotificationBatch{BundleID: b.BundleID, App: b.App, Subject: subject, Text: text, ThreadKey: key})
		}()
	}
	return w
}

// macNotifyTell is publish(): the agent's {status, apps}; a newly started
// agent hears it at once, not at the next change.
func (s *Server) macNotifyTell(a *personal.Agent, w *macnotify.Watcher, changed bool) {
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

// runMacNotify starts the watcher when Go owns it.
func (s *Server) runMacNotify(ctx context.Context) {
	if s.Personal == nil || !macNotifyGoOn(s.Registry) {
		return
	}
	w := s.newMacNotify(ctx)
	s.macNotify.mu.Lock()
	s.macNotify.w = w
	s.macNotify.mu.Unlock()
	w.Run(ctx)
}

// macNotifyPoll is the pollNotifications extra: a pass now, then the
// watcher's {status, apps}; nil before the watcher runs.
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
