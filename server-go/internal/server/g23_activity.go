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
//
// Once built, the recorder Go stands in for (recorderShadow) is the eager
// one: it follows the settings writes Node's would (updateConfig of the
// section, so a key the section drops keeps its value) instead of being
// rebuilt from today's section, and the woken Node is handed its history
// (built from the section Go built it from, then the same follows).

import (
	"bytes"
	"context"
	"errors"
	"log"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/activity"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// activitySvcIdle: Go stands in for the activity services now.
func (s *Server) activitySvcIdle() bool {
	return runtime.GOOS != "windows" && lazyIdleOn("ACTIVITYSVC") && s.idleFor("ACTIVITY")
}

// recorderShadow is the recorder ensureActivityServices() built in the
// idle Node Go stands in for, as the settings writes since left it.
type recorderShadow struct {
	mu    sync.Mutex
	built bool
	// build is the section it was built from ({} for none).
	build *jsonx.Object
	// cur is its config now; nil once it followed a section this port
	// does not compute (Node answers from then on, after the replay).
	cur *jsonx.Object
	// follow is what the woken recorder replays after it is built from
	// build: [cur] while updateConfig(cur) reproduces cur, else every
	// section since.
	follow []any
	// gen counts update-config's changes, for its undo.
	gen uint64
}

type shadowState struct {
	built      bool
	build, cur *jsonx.Object
	follow     []any
}

// buildLocked is the recorder's construction from section, once.
func (r *recorderShadow) buildLocked(home string, section any) bool {
	if r.built {
		return true
	}
	cfg, ok := activity.RecorderConfig(home, section)
	if !ok {
		return false
	}
	build, isObj := jsonx.AsObject(section)
	if isObj {
		build = jsonx.DeepClone(build).(*jsonx.Object)
	} else {
		build = jsonx.NewObject() // settings.activityRecorder ?? {}
	}
	r.built, r.build, r.cur, r.follow = true, build, cfg, nil
	return true
}

// followLocked is updateConfig(section) for a section Node has it follow
// (an object or array: typeof 'object').
func (r *recorderShadow) followLocked(section any) {
	switch section.(type) {
	case *jsonx.Object, []any:
	default:
		return
	}
	if !r.built {
		return
	}
	if r.cur != nil {
		if next, idem, ok := activity.FollowConfig(r.cur, section); ok {
			r.cur = next
			if idem {
				r.follow = []any{next}
			} else {
				r.follow = append(r.follow, jsonx.DeepClone(section))
			}
			return
		}
		r.cur = nil
	}
	r.follow = append(r.follow, jsonx.DeepClone(section))
}

func (r *recorderShadow) save() shadowState {
	return shadowState{r.built, r.build, r.cur, append([]any(nil), r.follow...)}
}

func (r *recorderShadow) restore(st shadowState) {
	r.built, r.build, r.cur, r.follow = st.built, st.build, st.cur, st.follow
}

// activityIdleConfig is the config of the recorder an idle Node holds:
// the one Go built (from the stored section, on the first call) and has
// followed the settings writes since. false: Node answers.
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
	r := &s.actRec
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.buildLocked(home, section) || r.cur == nil {
		return nil, false
	}
	return jsonx.DeepClone(r.cur).(*jsonx.Object), true
}

// activityFollowWrite is restartSettingsDependents' recorder line for a
// settings write made while Node is idle: the recorder follows a changed
// object section.
func (s *Server) activityFollowWrite(previous, current *jsonx.Object) {
	if current == nil {
		return
	}
	section := current.Val("activityRecorder")
	var was any
	if previous != nil {
		was = previous.Val("activityRecorder")
	}
	if bytes.Equal(jsonx.Marshal(was), jsonx.Marshal(section)) {
		return
	}
	s.actRec.mu.Lock()
	s.actRec.followLocked(section)
	s.actRec.gen++
	s.actRec.mu.Unlock()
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

// errNoShadow: the recorder is not one Go builds; Node runs the op.
var errNoShadow = errors.New("activity recorder not built in Go")

// activityControl is nodebridge.ActivityControl, with update-config and
// stop answered while Node is idle.
func (s *Server) activityControl(ctx context.Context, req *jsonx.Object) (*jsonx.Object, error) {
	if s.recOwned() { // G24: the recorder is Go's
		return s.recorderControl(ctx, req)
	}
	if s.activitySvcIdle() {
		switch req.Val("op") {
		case "stop":
			return okObject(), nil
		case "update-config":
			home := s.nodeGetenv("HOME")
			if cfg, ok := jsonx.AsObject(req.Val("config")); ok && s.Settings != nil && home != "" && !activity.HasIndexKey(cfg) {
				// Under the settings lock, as a settings write's follow
				// (settings lock, then the shadow's).
				r := &s.actRec
				var before shadowState
				var gen uint64
				saved, err := s.Settings.Mutate(ctx, func(st *jsonx.Object) error {
					r.mu.Lock()
					defer r.mu.Unlock()
					before = r.save()
					// ensureActivityServices(), then the save, then
					// updateConfig of the section saved (or kept).
					if !r.buildLocked(home, st.Val("activityRecorder")) {
						return errNoShadow
					}
					changed := activity.MergeRecorderSettings(st, cfg)
					r.followLocked(st.Val("activityRecorder"))
					r.gen++
					gen = r.gen
					if !changed {
						return errNoChange
					}
					return nil
				})
				if err != nil && !errors.Is(err, errNoChange) && gen != 0 {
					// Nothing was saved: undo, unless a write followed since.
					r.mu.Lock()
					if r.gen == gen {
						r.restore(before)
					}
					r.mu.Unlock()
				}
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
	r := &s.actRec
	r.mu.Lock()
	built, build, follow := r.built, r.build, append([]any(nil), r.follow...)
	r.mu.Unlock()
	var st nodebridge.ActivityState
	var err error
	if built {
		st, err = c.ActivityPrime(ctx, build, follow)
	} else {
		st, err = c.ActivityState(ctx, true)
	}
	if err != nil {
		log.Printf("[GoLazy] prime: activity services: %v", err)
		return
	}
	log.Printf("[GoLazy] prime: Node built the activity services (store %t, recorder replayed %t, %d follows)", st.Store, built, len(follow))
}
