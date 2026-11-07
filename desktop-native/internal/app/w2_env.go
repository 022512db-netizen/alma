package app

import (
	"strings"
	"time"

	mygo "github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// w2EnvNameMax is BrowserEnvironments' maxLength={40} (and slice(0, 40)).
const w2EnvNameMax = 40

// w2EnvNameCap cuts a name to 40 characters.
func w2EnvNameCap(s string) string {
	if len(s) <= w2EnvNameMax {
		return s
	}
	r := []rune(s)
	if len(r) <= w2EnvNameMax {
		return s
	}
	return string(r[:w2EnvNameMax])
}

// w2EnvNameTaken is useBrowserEnvironments' nameTaken: "default" is the
// built-in environment's name, and no two environments share a name
// (case-insensitive). except is the environment being edited.
func (a *App) w2EnvNameTaken(name string, except *bpEnv) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return false
	}
	if key == "default" {
		return true
	}
	for _, e := range a.bpEnvs() {
		if (except == nil || e.ID != except.ID) && strings.ToLower(e.Name) == key {
			return true
		}
	}
	return false
}

// w2ForgetEnv is the rest of useBrowserEnvironments' remove after the
// tabs closed: forgetPinsInEnvironment over every workspace's pins (not
// only the workspaces open this run), then — once the closed tabs' views
// are gone (300ms) — clearEnvironment on the environment's session, even
// if it was never opened this launch, with envClearFailed on failure.
func (a *App) w2ForgetEnv(envID string) {
	if envID == "" {
		return
	}
	pins := bpLoadPins()
	changed := false
	for k, list := range pins {
		var keep []bpPin
		for _, p := range list {
			if p.EnvID != envID {
				keep = append(keep, p)
			}
		}
		if len(keep) != len(list) {
			changed = true
			if len(keep) == 0 {
				delete(pins, k)
			} else {
				pins[k] = keep
			}
		}
	}
	if changed {
		artPrefSet(bpPinsKey, pins)
	}
	s := a.bpS()
	if a.win == nil || !mygo.WebViewAvailable() {
		return // no app running (tests): there is no session store to clear
	}
	sess := a.bpSession(envID)
	delete(s.sessions, envID)
	go func() {
		time.Sleep(300 * time.Millisecond)
		if err := sess.ClearData(mygo.SiteDataAll); err != nil {
			msg := err.Error()
			a.update(func() {
				a.pushToast(toastError, i18n.T("artifactsUi.envClearFailed", "Could not erase the environment’s data"), msg)
			})
		}
	}()
}
