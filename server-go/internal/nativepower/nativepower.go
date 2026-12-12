// Package nativepower answers POST /api/native-power (electron/server.ts,
// powerMonitor.nativeUpdate in electron/headless/electron-shim.ts) while
// the lazy Node child is idle (G23). The native desktop app posts its power
// feed there every few seconds: idle time, window focus, the displays,
// Screen Recording and Accessibility, and lock / unlock / suspend / resume
// as they happen. Proxied, the first post started Node at every launch.
//
// While Node is idle Go checks each update as nativeUpdate does (the same
// 400s, fields before a bad one kept) and keeps the latest state; a power
// event has no handler to run, as no Node service is up. When Node starts
// it is handed that state in one update (the idle time grown since, and
// lock-screen when the screen is still locked) before any later post
// reaches it. With Node up every post is Node's.
package nativepower

import (
	"context"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name.
const Group = "native-power"

// Path is the route.
const Path = "/api/native-power"

var powerEvents = map[string]bool{"suspend": true, "resume": true, "lock-screen": true, "unlock-screen": true, "shutdown": true}

// Service keeps the feed while Node is idle.
type Service struct {
	// Idle reports a lazy Node child that is not up (nil: never).
	Idle func() bool
	// WaitReady waits for the Node child.
	WaitReady func(ctx context.Context) error
	// Forward posts one update to Node's route.
	Forward func(ctx context.Context, body []byte) error
	// Now is time.Now (tests set it).
	Now func() time.Time
	// Observe (G24) hears each power event the feed carries, Node up or
	// idle: the recorder that runs in Go follows lock and suspend.
	Observe func(event string)

	mu            sync.Mutex
	owed          bool
	displays      any
	screenAccess  *bool
	accessibility *bool
	idleSeconds   float64
	idleAt        time.Time
	hasIdle       bool
	focused       *bool
	locked        bool
	// The grants as the shim holds them (nativeScreenAccess,
	// nativeAccessibility): never handed off, Node up or idle (G24).
	seenScreen, seenAX *bool
	// The displays as the shim holds them (nativeDisplays), likewise
	// (G201e2: the screen session in Go reads them).
	seenDisplays []any
	// The idle time and focus as the shim holds them, likewise (G37b:
	// AtDesk): kept across hand-offs, Node up or idle.
	seenIdle    float64
	seenIdleAt  time.Time
	hasSeenIdle bool
	seenFocused bool
}

// Grants is the shim's systemPreferences: getMediaAccessStatus('screen')
// === 'granted' ('granted' until the feed says otherwise) and
// isTrustedAccessibilityClient (false until the feed says true).
func (s *Service) Grants() (screen, ax bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seenScreen == nil || *s.seenScreen, s.seenAX != nil && *s.seenAX
}

// Displays is the shim's nativeDisplays: the native app's last valid list
// of {id, label, bounds, workArea, scaleFactor, rotation, internal,
// primary}, nil before it has sent one.
// Locked: the screen is locked, as the native app's lock-screen and
// unlock-screen events say (the shim's getSystemIdleState(0) "locked").
func (s *Service) Locked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.locked
}

func (s *Service) Displays() []any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seenDisplays
}

// observeLocked keeps the grants of an update and names its power event
// ("" none). The shim reads the fields in this order and stops at a bad
// one.
func (s *Service) observeLocked(in *jsonx.Object) string {
	if v, ok := in.Get("displays"); ok {
		if !validDisplays(v) {
			return ""
		}
		s.seenDisplays = v.([]any)
	}
	if v, ok := in.Get("screenAccess"); ok {
		t := v == true
		s.seenScreen = &t
	}
	if v, ok := in.Get("accessibility"); ok {
		t := v == true
		s.seenAX = &t
	}
	if v, ok := in.Get("idleSeconds"); ok {
		f, isNum := v.(float64)
		if !isNum || math.IsInf(f, 0) || math.IsNaN(f) || f < 0 {
			return ""
		}
		s.seenIdle, s.seenIdleAt, s.hasSeenIdle = f, s.now(), true
	}
	if v, ok := in.Get("focused"); ok {
		s.seenFocused = v == true
	}
	if e, ok := in.Val("event").(string); ok && powerEvents[e] {
		return e
	}
	return ""
}

// Register adds the route.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodPost, Path, Group, true, s.post)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// AtDesk is userIsAtDesk() in electron/server.ts on the shim's view of the
// feed (G37b): the Mac was touched within a minute, five while an Alma
// window is in front. getSystemIdleTime is 0 before the first feed, so a
// Mac that never sent one counts as at the desk.
func (s *Service) AtDesk() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	idle := s.systemIdleLocked()
	limit := 60.0
	if s.seenFocused {
		limit = 300
	}
	return idle < limit
}

// SystemIdleTime is the shim's powerMonitor.getSystemIdleTime(): seconds
// since the computer was last touched, 0 before the first feed (G434).
func (s *Service) SystemIdleTime() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.systemIdleLocked()
}

func (s *Service) systemIdleLocked() float64 {
	if !s.hasSeenIdle {
		return 0
	}
	return math.Floor(s.seenIdle + float64(s.now().Sub(s.seenIdleAt).Milliseconds())/1000)
}

func isLoopback(remoteAddr string) bool {
	h, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	return h == "127.0.0.1" || h == "::1" || h == "::ffff:127.0.0.1"
}

func (s *Service) post(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	if !isLoopback(r.RemoteAddr) {
		httpx.Error(w, r, http.StatusForbidden, "loopback only")
		return nil
	}
	var event string
	defer func() {
		if event != "" && s.Observe != nil {
			s.Observe(event)
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Idle == nil || !s.Idle() {
		if len(b) > 0 && !over && r.Header.Get("Content-Encoding") == "" {
			if v, err := jsonx.Parse(b); err == nil {
				if o, ok := jsonx.AsObject(v); ok {
					event = s.observeLocked(o)
				}
			}
		}
		if s.owed && s.WaitReady != nil {
			// What Go kept goes first; then this post, through the proxy.
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			if s.WaitReady(ctx) == nil {
				s.flushLocked(ctx)
			}
			cancel()
		}
		return httpx.ErrDefer
	}
	in := jsonx.NewObject()
	if len(b) > 0 || over || r.Header.Get("Content-Encoding") != "" {
		o, ok := httpx.JSONBody(r, b, over)
		if !ok {
			return httpx.ErrDefer
		}
		in = o
	}
	event = s.observeLocked(in) // the fields before a bad one are kept
	if msg := s.applyLocked(in); msg != "" {
		httpx.Error(w, r, http.StatusBadRequest, msg)
		return nil
	}
	o := jsonx.NewRecord(1)
	o.Set("success", true)
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// applyLocked is nativeUpdate: "" or its error, the fields before it kept.
func (s *Service) applyLocked(in *jsonx.Object) string {
	if v, ok := in.Get("displays"); ok {
		if !validDisplays(v) {
			return "displays must be a non-empty list of {id, bounds}"
		}
		s.displays, s.owed = v, true
	}
	if v, ok := in.Get("screenAccess"); ok {
		t := v == true
		s.screenAccess, s.owed = &t, true
	}
	if v, ok := in.Get("accessibility"); ok {
		t := v == true
		s.accessibility, s.owed = &t, true
	}
	if v, ok := in.Get("idleSeconds"); ok {
		f, isNum := v.(float64)
		if !isNum || math.IsInf(f, 0) || math.IsNaN(f) || f < 0 {
			return "idleSeconds must be a number >= 0"
		}
		s.idleSeconds, s.idleAt, s.hasIdle, s.owed = f, s.now(), true, true
	}
	if v, ok := in.Get("focused"); ok {
		t := v == true
		s.focused, s.owed = &t, true
	}
	if v, ok := in.Get("event"); ok {
		e, isStr := v.(string)
		if !isStr || !powerEvents[e] {
			return "unknown event"
		}
		switch e {
		case "lock-screen":
			s.locked, s.owed = true, true
		case "unlock-screen":
			s.locked = false
		}
	}
	return ""
}

// validDisplays is shimDisplays(v) !== null.
func validDisplays(v any) bool {
	a, ok := v.([]any)
	if !ok || len(a) == 0 {
		return false
	}
	for _, d := range a {
		o, ok := jsonx.AsObject(d)
		if !ok {
			return false
		}
		if _, ok := o.Val("id").(float64); !ok {
			return false
		}
		if !validRect(o.Val("bounds")) {
			return false
		}
	}
	return true
}

// validRect is shimRect(v) !== null.
func validRect(v any) bool {
	o, ok := jsonx.AsObject(v)
	if !ok {
		return false
	}
	for _, k := range []string{"x", "y", "width", "height"} {
		f, ok := o.Val(k).(float64)
		if !ok || math.IsInf(f, 0) || math.IsNaN(f) {
			return false
		}
	}
	return true
}

// Update is the one update that hands Node the state kept (nil: none).
func (s *Service) Update() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked()
}

func (s *Service) updateLocked() []byte {
	if !s.owed {
		return nil
	}
	o := jsonx.NewObject()
	if s.displays != nil {
		o.Set("displays", s.displays)
	}
	if s.screenAccess != nil {
		o.Set("screenAccess", *s.screenAccess)
	}
	if s.accessibility != nil {
		o.Set("accessibility", *s.accessibility)
	}
	if s.hasIdle {
		o.Set("idleSeconds", s.idleSeconds+s.now().Sub(s.idleAt).Seconds())
	}
	if s.focused != nil {
		o.Set("focused", *s.focused)
	}
	if s.locked {
		o.Set("event", "lock-screen")
	}
	if o.Len() == 0 {
		return nil
	}
	return jsonx.Marshal(o)
}

func (s *Service) flushLocked(ctx context.Context) {
	body := s.updateLocked()
	s.owed, s.displays, s.screenAccess, s.accessibility = false, nil, nil, nil
	s.hasIdle, s.focused, s.locked = false, nil, false
	if body == nil || s.Forward == nil {
		return
	}
	if err := s.Forward(ctx, body); err != nil {
		log.Printf("[nativepower] handing the power feed to Node failed: %v", err)
		return
	}
	log.Printf("[nativepower] power feed kept while Node was idle handed to Node")
}

// Parked (G238b): the lazy Node child was parked and the power feed it was
// handed went with it. What the shim holds (the seen fields, kept Node up
// or idle) is owed again, so the next healthy child starts from the native
// app's state rather than none. Kill switch ALMA_NODE_PARK_REARM=1.
func (s *Service) Parked() {
	if os.Getenv("ALMA_NODE_PARK_REARM") == "1" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seenDisplays != nil {
		s.displays, s.owed = s.seenDisplays, true
	}
	if s.seenScreen != nil {
		t := *s.seenScreen
		s.screenAccess, s.owed = &t, true
	}
	if s.seenAX != nil {
		t := *s.seenAX
		s.accessibility, s.owed = &t, true
	}
	if s.hasSeenIdle {
		s.idleSeconds, s.idleAt, s.hasIdle, s.owed = s.seenIdle, s.seenIdleAt, true, true
	}
	if s.seenFocused { // a fresh child's focus is false already
		t := true
		s.focused, s.owed = &t, true
	}
}

// Resync hands a Node child that just became ready the state kept.
func (s *Service) Resync() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushLocked(ctx)
}
