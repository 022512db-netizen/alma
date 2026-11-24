package app

import (
	"encoding/json"
	"sync/atomic"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// Settings → Network → Remote computers: the roads a remote computer's
// tunnel may take (Discord: pseudoyu). settings.network.remoteRoutes holds
// lan / tailnet / relay; a road is off only when its value is false.

const fxRoutesPath = "network.remoteRoutes."

var (
	fxRoutes    atomic.Pointer[herdr.RemoteRoutes]
	fxRemoteHot atomic.Pointer[herdr.RemoteHosts] // hdmRemote, once made
)

func fxRoutesGet() herdr.RemoteRoutes {
	if r := fxRoutes.Load(); r != nil {
		return *r
	}
	return herdr.RemoteRoutes{}
}

// fxParseRoutes reads settings.network's remoteRoutes.
func fxParseRoutes(network json.RawMessage) herdr.RemoteRoutes {
	var n struct {
		Routes map[string]any `json:"remoteRoutes"`
	}
	_ = json.Unmarshal(network, &n)
	off := func(k string) bool { v, ok := n.Routes[k].(bool); return ok && !v }
	r := herdr.RemoteRoutes{NoLan: off("lan"), NoTailnet: off("tailnet"), NoRelay: off("relay")}
	if r.NoDirect() && r.NoRelay {
		return herdr.RemoteRoutes{} // all off reads as the default, never as no road at all
	}
	return r
}

// fxNetSetRoutes takes settings.network on every load and
// settings_updated; open tunnels on a road just switched off redial.
func fxNetSetRoutes(network json.RawMessage) {
	r := fxParseRoutes(network)
	if old := fxRoutes.Swap(&r); old != nil && *old == r {
		return
	}
	if m := fxRemoteHot.Load(); m != nil {
		go m.Reroute()
	}
}
