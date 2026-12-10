package server

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/simulators"
	"github.com/yetone/alma/server-go/internal/terminal"
)

// G199: the phone's Simulator screen (/ws/simulator/<udid>) for an iOS
// simulator on Go, its video through the native app's WebRTC bridge the
// host socket already carries (iabhost rtc.go). G200: an Android
// emulator's too, with the boot-in-progress map Go's own then.
// ALMA_NODE_SIMULATOR_LIVE=1 leaves every one to Node,
// ALMA_NODE_ANDROID_LIVE=1 the Android ones.

func (s *Server) startSimulatorLive() {
	if s.Iab == nil || os.Getenv("ALMA_NODE_SIMULATOR_LIVE") == "1" {
		return
	}
	s.SimLive = &simulators.Live{
		RTC:     simRTC{s.Iab},
		SimTool: s.simToolPath,
		Logf:    log.Printf,
	}
	// A paired phone removed: its Simulator screen closes too.
	s.Iab.OnClosePhones(s.SimLive.ClosePhones)
}

// goAndroidLive: Go serves Android emulators' live screens.
func (s *Server) goAndroidLive() bool {
	return s.SimLive != nil && os.Getenv("ALMA_NODE_ANDROID_LIVE") != "1"
}

// androidBoot is the boot route's BootBridge: Node's booting map while the
// live view is Node's, Go's own once it is Go's.
func (s *Server) androidBoot(ctx context.Context, op string, args *jsonx.Object) (*jsonx.Object, error) {
	if s.goAndroidLive() {
		return simulators.OwnBoot(ctx, op, args)
	}
	return s.Bridge.AndroidBoot(ctx, op, args)
}

// simRTC is the hub's bridge as simulators.RTC.
type simRTC struct{ h *iabhost.Hub }

func (a simRTC) Available() bool   { return a.h.RTCAvailable() }
func (a simRTC) IceServers() []any { return a.h.IceServers() }
func (a simRTC) Create(o simulators.RTCOptions, ev simulators.RTCEvents) (simulators.RTCSession, error) {
	sess, err := a.h.CreateRTC(iabhost.RTCOptions{
		IceServers: o.IceServers, RelayOnly: o.RelayOnly,
		Width: o.Width, Height: o.Height,
		MaxBitrate: o.MaxBitrate, StartBitrate: o.StartBitrate, MinBitrate: o.MinBitrate,
	}, iabhost.RTCHandlers{Offer: ev.Offer, Ice: ev.Ice, State: ev.State, Input: ev.Input, Stats: ev.Stats})
	if err != nil {
		return nil, err
	}
	return sess, nil
}

// simToolPath is resolveSimTool(): Resources/SimTool.app packaged, the
// repo's simtool/SimTool.app in dev.
func (s *Server) simToolPath() string {
	p, ok := s.nodePaths()
	if !ok {
		return ""
	}
	tail := filepath.Join("SimTool.app", "Contents", "MacOS", "SimTool")
	var candidates []string
	if p.ResourcesPath != "" {
		candidates = append(candidates, filepath.Join(p.ResourcesPath, tail))
	}
	candidates = append(candidates,
		filepath.Join(p.Dirname, "..", "..", "simtool", tail),
		filepath.Join(p.Dirname, "..", "..", "..", "simtool", tail),
		filepath.Join(p.AppPath, "simtool", tail),
		filepath.Join(p.AppPath, "..", "simtool", tail))
	for _, c := range candidates {
		if existsSync(c) {
			return c
		}
	}
	return ""
}

// simulatorSocket serves /ws/simulator/<iOS udid> (Node matched the
// pathname's prefix).
func (s *Server) simulatorSocket(w http.ResponseWriter, r *http.Request) bool {
	if s.SimLive == nil {
		return false
	}
	p := terminal.Pathname(r.RequestURI)
	rest, ok := strings.CutPrefix(p, simulators.LivePrefix)
	if !ok {
		return false
	}
	id, ok := iabhost.DecodeComponent(rest)
	if !ok || !simulators.Owns(id) || (simulators.IsAndroid(id) && !s.goAndroidLive()) {
		return false
	}
	phone := isPhoneRequest(r.Header)
	if phone && s.Bridge != nil {
		s.Bridge.PhoneSeen()
	}
	s.SimLive.ServeHTTP(w, r, id, s.revoked(r.Context(), r.Header), phone)
	return true
}
