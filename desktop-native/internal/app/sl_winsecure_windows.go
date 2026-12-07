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

// slwUnlock types password into Windows' sign-in screen.
//
// The curtain (the time and the date) is lifted with Ctrl+Alt+Del, which
// the service may send; the box is cleared and the password typed with
// secure-only input, so not a key of it can reach the user's desktop if the
// session unlocked or the box went away meanwhile; Enter submits it, and
// the session is watched until it unlocks.
func slwUnlock(password string) (string, error) {
	st, err := slwSecure.State()
	if err != nil {
		return "", err
	}
	if !st.Locked {
		return "not_locked", nil
	}
	if !st.Secure {
		_ = slwSecure.SAS()
		if !slwWaitSecure(2 * time.Second) {
			// Ctrl+Alt+Del not allowed: any key lifts the curtain too.
			_ = slwUnlockKeys(false, slwKeyTap(slwVKControl)...)
			if !slwWaitSecure(2 * time.Second) {
				return "", errors.New("Windows didn't show its sign-in screen")
			}
		}
		// The box takes the focus a moment after the screen shows.
		time.Sleep(600 * time.Millisecond)
	}
	keys := []slwKeyInput{
		{VK: slwVKControl}, {VK: 'A'}, {VK: 'A', Flags: slwKeyUp}, {VK: slwVKControl, Flags: slwKeyUp},
		{VK: slwVKBack}, {VK: slwVKBack, Flags: slwKeyUp},
	}
	for _, u := range slwTextUnits(password) {
		keys = append(keys,
			slwKeyInput{Scan: uint16(u), Flags: slwKeyUnicode},
			slwKeyInput{Scan: uint16(u), Flags: slwKeyUnicode | slwKeyUp})
	}
	if err := slwUnlockKeys(true, keys...); err != nil {
		if errors.Is(err, secdesk.ErrNotSecure) {
			if st, e := slwSecure.State(); e == nil && !st.Locked {
				return "unlocked", nil // signed in at the computer meanwhile
			}
			return "", errors.New("Windows closed its sign-in screen before the password went in; try again")
		}
		return "", err
	}
	// A PIN may have signed in by itself as its last digit went in: then
	// Enter would land in an app.
	time.Sleep(150 * time.Millisecond)
	if st, err := slwSecure.State(); err == nil && !st.Locked {
		return "unlocked", nil
	}
	if err := slwUnlockKeys(true, slwKeyTap(slwVKReturn)...); err != nil && !errors.Is(err, secdesk.ErrNotSecure) {
		return "", err
	}
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		time.Sleep(250 * time.Millisecond)
		st, err := slwSecure.State()
		if err != nil {
			return "", err
		}
		if !st.Locked {
			return "unlocked", nil
		}
	}
	// "The password is incorrect": OK it, so the next try finds the box.
	// Secure-only: it can't reach an app.
	_ = slwUnlockKeys(true, slwKeyTap(slwVKReturn)...)
	return "still_locked", nil
}

func slwKeyTap(vk uint16) []slwKeyInput {
	return []slwKeyInput{{VK: vk}, {VK: vk, Flags: slwKeyUp}}
}

func slwUnlockKeys(secureOnly bool, keys ...slwKeyInput) error {
	for i := range keys {
		keys[i].Type = slwInputKeyboard
	}
	return slwSecureSend(unsafe.Pointer(&keys[0]), len(keys), secureOnly)
}

func slwWaitSecure(d time.Duration) bool {
	for deadline := time.Now().Add(d); time.Now().Before(deadline); {
		if st, err := slwSecure.State(); err == nil && (st.Secure || !st.Locked) {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

var slwLockWorkStation = slwUser32.NewProc("LockWorkStation")

// slwLock locks the session (the phone leaving after it unlocked it).
func slwLock() error {
	if r, _, err := slwLockWorkStation.Call(); r == 0 {
		return err
	}
	return nil
}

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
