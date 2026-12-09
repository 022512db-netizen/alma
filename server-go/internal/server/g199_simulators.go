package server

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/iabhost"
	"github.com/yetone/alma/server-go/internal/simulators"
	"github.com/yetone/alma/server-go/internal/terminal"
)

// G199: the phone's Simulator screen (/ws/simulator/<udid>) for an iOS
// simulator on Go, its video through the native app's WebRTC bridge the
// host socket already carries (iabhost rtc.go). Android emulators stay
// Node's; ALMA_NODE_SIMULATOR_LIVE=1 leaves every one to Node.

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

// simRTC is the hub's bridge as simulators.RTC.
type simRTC struct{ h *iabhost.Hub }

func (a simRTC) Available() bool   { return a.h.RTCAvailable() }
func (a simRTC) IceServers() []any { return a.h.IceServers() }
func (a simRTC) Create(o simulators.RTCOptions, ev simulators.RTCEvents) (simulators.RTCSession, error) {
	sess, err := a.h.CreateRTC(iabhost.RTCOptions(o), iabhost.RTCHandlers(ev))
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
	if !ok || !simulators.Owns(id) {
		return false
	}
	phone := isPhoneRequest(r.Header)
	if phone && s.Bridge != nil {
		s.Bridge.PhoneSeen()
	}
	s.SimLive.ServeHTTP(w, r, id, s.revoked(r.Context(), r.Header), phone)
	return true
}
