package server

// G23: the activity services while the lazy Node child is idle. Node's
// ensureActivityServices() builds the store, a recorder from
// settings.activityRecorder, the analyzer and the embedder, and starts
// none of them; the routes that run it (GET/PUT /config, the semantic
// search, analyze, the summary generators) and every read after them
// (activityOwed) are answered by Go as that Node would:
//
//   - the state: store true, the recorder's getStatus() as constructed
//     (not running, no session, the config of RecorderConfig);
//   - op update-config: saveActivityRecorderConfig, the settings section
//     merged and saved under the settings lock and settings_updated
//     broadcast (the recorder's config follows the section);
//   - op stop: no recorder runs, nothing to stop.
//
// op start (the recorder itself) and permissions (Electron's) are Node's.
// A Node woken after Go stood in builds the services before any request
// reaches it (activityPrime, nodechild's Prime), so its turns see the
// store as the eager Node's do. Kill switch ALMA_NODE_GEN_LAZY_ACTIVITYSVC=1
// (with ALMA_NODE_GEN_LAZY_ACTIVITY=1, G19b's and G22's answers).

import (
	"context"
	"errors"
	"log"
	"runtime"
	"strconv"
	"time"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// activitySvcIdle: Go stands in for the activity services now.
func (s *Server) activitySvcIdle() bool {
	return runtime.GOOS != "windows" && lazyIdleOn("ACTIVITYSVC") && s.idleFor("ACTIVITY")
}

// activityIdleConfig is the recorder config an idle Node's
// ensureActivityServices() would build now.
func (s *Server) activityIdleConfig(ctx context.Context) (*jsonx.Object, bool) {
	home := s.nodeGetenv("HOME")
	if home == "" || s.Settings == nil {
		return nil, false
	}
	st, err := s.Settings.Stored(ctx)
	if err != nil {
		return nil, false
	}
	var section any
	if st != nil { // nil: no settings row yet
		section = st.Val("activityRecorder")
	}
	return activity.RecorderConfig(home, section)
}

// activityEnsuredIdle is the bridge's answer to an ensure while Node is
// idle: the services exist (activityOwed), the recorder constructed.
func (s *Server) activityEnsuredIdle(ctx context.Context) (nodebridge.ActivityState, bool) {
	if !s.activitySvcIdle() {
		return nodebridge.ActivityState{}, false
	}
	cfg, ok := s.activityIdleConfig(ctx)
	if !ok {
		return nodebridge.ActivityState{}, false
	}
	s.activityOwed.Store(true)
	return nodebridge.ActivityState{Store: true, Recorder: activity.FreshRecorderStatus(cfg)}, true
}

// errNoChange aborts the settings transaction when the merge changes
// nothing (Node saves nothing and broadcasts nothing).
var errNoChange = errors.New("activity recorder settings unchanged")

// activityControl is nodebridge.ActivityControl, with update-config and
// stop answered while Node is idle.
func (s *Server) activityControl(ctx context.Context, req *jsonx.Object) (*jsonx.Object, error) {
	if s.activitySvcIdle() {
		switch req.Val("op") {
		case "stop":
			return okObject(), nil
		case "update-config":
			if cfg, ok := jsonx.AsObject(req.Val("config")); ok && s.Settings != nil {
				saved, err := s.Settings.Mutate(ctx, func(st *jsonx.Object) error {
					if !activity.MergeRecorderSettings(st, cfg) {
						return errNoChange
					}
					return nil
				})
				if err == nil || errors.Is(err, errNoChange) {
					s.activityOwed.Store(true) // the op ensured the services first
					if err == nil {
						s.Settings.Broadcast("settings_updated", saved)
					}
					log.Printf("[GoLazy] activity recorder config saved in Go (Node idle)")
					return okObject(), nil
				}
				// Nothing was written: Node runs the op.
			}
		}
	}
	return s.Bridge.ActivityControl(ctx, req)
}

func okObject() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("ok", true)
	return o
}

// activityPrime runs before a starting Node is marked ready: after Go
// stood in for ensureActivityServices(), the child builds the services
// before any request reaches it, as the eager Node held them.
func (s *Server) activityPrime(ctx context.Context, port int) {
	if !s.activityOwed.Load() || !lazyIdleOn("ACTIVITYSVC") {
		return
	}
	c := nodebridge.New(func() string { return "127.0.0.1:" + strconv.Itoa(port) }, s.Secret)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	st, err := c.ActivityState(ctx, true)
	if err != nil {
		log.Printf("[GoLazy] prime: activity services: %v", err)
		return
	}
	log.Printf("[GoLazy] prime: Node built the activity services (store %t)", st.Store)
}
