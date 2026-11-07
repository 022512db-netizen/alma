package platform

// ProxyMode is how a data store's pages reach the network
// (ProxyConfig.Mode).
type ProxyMode int

const (
	// ProxySystem uses the system's proxy settings, the engines' default.
	ProxySystem ProxyMode = iota
	// ProxyDirect connects directly, whatever the system's settings.
	ProxyDirect
	// ProxyFixed goes through the proxy of ProxyConfig.
	ProxyFixed
)

// ProxyConfig is the proxy of a data store (ProxyController).
type ProxyConfig struct {
	Mode ProxyMode
	// Scheme is the proxy's protocol for ProxyFixed: "http" (an HTTP
	// proxy, which tunnels HTTPS with CONNECT) or "socks5".
	Scheme string
	Host   string
	Port   int
	// Username and Password sign in to the proxy, when it asks.
	Username, Password string
}

// ProxyController is an AppController that routes the pages of a data
// store through a proxy. A backend whose AppController isn't one keeps
// the system's settings.
type ProxyController interface {
	// SetDataStoreProxy sets the proxy of the pages of store, the default
	// store for nil, for the requests that follow. Main thread only.
	SetDataStoreProxy(store DataStore, cfg ProxyConfig) error
}

// ProxyLiveReporter is a ProxyController that tells whether a store's
// proxy can change once its pages run. Backends that aren't one can.
type ProxyLiveReporter interface {
	ProxyLive() bool
}

// ErrProxyNeedsRestart is returned by SetDataStoreProxy on a backend
// whose engine takes its proxy at start (WebView2) once it runs: the
// proxy applies at the next run.
var ErrProxyNeedsRestart = errorString("the web engine already runs; the proxy applies at the next start of the app")

type errorString string

func (e errorString) Error() string { return string(e) }
