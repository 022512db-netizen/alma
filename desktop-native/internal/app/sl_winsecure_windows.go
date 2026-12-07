//go:build windows

package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
	"unsafe"

	"github.com/yetone/alma/desktop-native/internal/secdesk"
)

// The lock screen and UAC prompts through the Alma Screen service
// (internal/secdesk): this app, running as the user, can neither see nor
// drive Winlogon's desktop, so while it is in front, grabs and input go to
// the service's SYSTEM agent instead, and unlocking types the password
// there.

var (
	slwSecure       secdesk.Client
	slwSecureMu     sync.Mutex
	slwSecureAt     time.Time
	slwSecureCached bool
)

// slwSecureUp says whether the service is there to ask, checked at most
// every two seconds (a query of the service manager).
func slwSecureUp() bool {
	slwSecureMu.Lock()
	defer slwSecureMu.Unlock()
	if time.Since(slwSecureAt) < 2*time.Second {
		return slwSecureCached
	}
	slwSecureAt = time.Now()
	_, err := slwSecure.State()
	slwSecureCached = err == nil
	return slwSecureCached
}

// slwSecureForget drops the cached answer (after installing or removing
// the service).
func slwSecureForget() {
	slwSecureMu.Lock()
	slwSecureAt = time.Time{}
	slwSecureMu.Unlock()
	slwSecure.Close()
}

// slwSecureGrab grabs mon scaled to w×h through the agent (top-down BGRA).
func slwSecureGrab(mon slwRect, w, h int, cursor bool) ([]byte, error) {
	px, _, err := slwSecure.Grab(secdesk.GrabRequest{
		Rect: secdesk.Rect{Left: mon.Left, Top: mon.Top, Right: mon.Right, Bottom: mon.Bottom},
		W:    w, H: h, Cursor: cursor,
	})
	return px, err
}

// slwSecureShot is slwShot through the agent.
func slwSecureShot(req slwShotRequest) ([]byte, int, int, error) {
	mon, err := slwMonitor(req.DisplayID)
	if err != nil {
		return nil, 0, 0, err
	}
	w, h := slwFit(int(mon.Right-mon.Left), int(mon.Bottom-mon.Top), req.MaxWidth)
	if w == 0 {
		return nil, 0, 0, errors.New("no display to capture")
	}
	px, err := slwSecureGrab(mon, w, h, req.Cursor)
	if err != nil {
		return nil, 0, 0, err
	}
	jpg, err := slwJPEG(px, w, h, req.Quality)
	return jpg, w, h, err
}

// slwSecureSend is slwSend through the agent.
func slwSecureSend(p unsafe.Pointer, n int, secureOnly bool) error {
	raw := unsafe.Slice((*byte)(p), n*secdesk.InputSize)
	if secureOnly {
		return slwSecure.InputSecure(raw, n)
	}
	return slwSecure.Input(raw, n)
}

// slwScreenState is /screen/state: whether the session is locked, and
// whether the service is there to unlock it.
type slwScreenStateReply struct {
	Locked bool `json:"locked"`
	// Secure: Winlogon's desktop is in front (the sign-in box, a UAC prompt).
	Secure bool `json:"secure"`
	// Service: the Alma Screen service answers, so the lock screen can be
	// seen and unlocked from the phone.
	Service bool `json:"service"`
	// Installed: the service is installed (it may be stopped).
	Installed bool `json:"installed"`
}

func slwScreenState() slwScreenStateReply {
	st, err := slwSecure.State()
	if err != nil {
		locked := slwQuerySessionLocked()
		return slwScreenStateReply{Locked: locked, Secure: locked || slwCheckDesktop() != nil, Installed: secdesk.Installed()}
	}
	return slwScreenStateReply{Locked: st.Locked, Secure: st.Secure, Service: true, Installed: true}
}

// slwUnlock types password into Windows' sign-in screen (secdesk.Client.Unlock).
func slwUnlock(password string) (string, error) { return slwSecure.Unlock(password) }

// slwLock locks the session (the phone leaving after it unlocked it).
func slwLock() error { return secdesk.Lock() }

var slwUnlockMu sync.Mutex

// slwLockRoutes: the lock screen, for screen-windows.ts.
//
//	POST /screen/state            -> {locked, secure, service, installed}
//	POST /screen/unlock {password} -> {outcome: unlocked|not_locked|still_locked} | {error, code?}
//	POST /screen/lock             -> {success}
func slwLockRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /screen/state", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(slwScreenState())
	})
	mux.HandleFunc("POST /screen/unlock", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
			return
		}
		slwUnlockMu.Lock()
		outcome, err := slwUnlock(req.Password)
		slwUnlockMu.Unlock()
		if err != nil {
			if errors.Is(err, secdesk.ErrNoService) || errors.Is(err, secdesk.ErrOldService) {
				err = errSlwLocked
			}
			slwError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"outcome": outcome})
	})
	mux.HandleFunc("POST /screen/lock", func(w http.ResponseWriter, r *http.Request) {
		if err := slwLock(); err != nil {
			slwError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	})
}
