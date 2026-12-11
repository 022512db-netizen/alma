package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
)

// systemProxyPath is where Node asks Go for the system proxy of a URL
// (network.ts resolveSystemProxy, G359).
const systemProxyPath = "/__alma_go/system-proxy"

// nodeSystemProxy (ALMA_NODE_SYSTEM_PROXY=1) puts the system proxy back
// in Node: Go asks it again, and Node does not ask Go.
func nodeSystemProxy() bool { return os.Getenv("ALMA_NODE_SYSTEM_PROXY") == "1" }

// systemProxy answers network.proxy type "system" for target: the proxy
// URI from the operating system's settings, "" to go direct. Node's
// answer came from the headless shim's resolveProxy, which is "DIRECT"
// for every URL, so the setting never proxied anything in the native app
// and each fetch under it woke Node to hear so.
func (s *Server) systemProxy(ctx context.Context, target string) (string, error) {
	if nodeSystemProxy() {
		return s.Bridge.ResolveProxy(ctx, target)
	}
	if s.sysProxy == nil {
		return "", nil
	}
	return s.sysProxy.Resolve(ctx, target)
}

// serveSystemProxy is Node's question: {url} -> {uri|null}.
func (s *Server) serveSystemProxy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil || body.URL == "" {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"uri":null}`))
		return
	}
	uri := ""
	if s.sysProxy != nil { // never the Node bridge: Node is the one asking
		uri, _ = s.sysProxy.Resolve(r.Context(), body.URL)
	}
	if uri == "" {
		w.Write([]byte(`{"uri":null}`))
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"uri": uri})
}
