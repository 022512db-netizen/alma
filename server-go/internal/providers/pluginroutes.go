package providers

import (
	"net/http"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// The plugin-provider account routes (authenticatePluginProvider,
// logoutPluginProvider, getProviderAccounts, removeProviderAccount,
// refreshProviderQuotas in electron/server.ts). Each one first checks
// providerRegistry.isPluginProvider — the id starts with "plugin:" — and
// answers 400 {error:'Not a plugin provider'} otherwise; Go answers that.
// Everything past it calls the plugin's own JS (sign-in, accounts, quotas)
// in Node's plugin host, which is the work Node stays for: a plugin id
// goes to Node. A request with a body also goes to Node (express.json may
// reject it before the handler).
//
// ALMA_NODE_PROVIDER_PLUGIN_ROUTES=1 keeps all five in Node.

// PluginRoutesEnabled is false under ALMA_NODE_PROVIDER_PLUGIN_ROUTES=1.
func PluginRoutesEnabled() bool { return os.Getenv("ALMA_NODE_PROVIDER_PLUGIN_ROUTES") != "1" }

func (s *Service) registerPluginRoutes(r *router.Registry) {
	if !PluginRoutesEnabled() {
		return
	}
	r.Handle(http.MethodPost, "/api/providers/:id/authenticate", Group, true, notPlugin)
	r.Handle(http.MethodPost, "/api/providers/:id/logout", Group, true, notPlugin)
	r.Handle(http.MethodGet, "/api/providers/:id/accounts", Group, true, notPlugin)
	r.Handle(http.MethodDelete, "/api/providers/:id/accounts/:accountId", Group, true, notPlugin)
	r.Handle(http.MethodPost, "/api/providers/:id/refresh-quotas", Group, true, notPlugin)
}

// notPlugin answers the routes' isPluginProvider check for an id that is
// not a plugin provider's, and defers the rest.
func notPlugin(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	if len(body) > 0 || over || strings.HasPrefix(router.Param(r, "id"), "plugin:") {
		return httpx.ErrDefer
	}
	httpx.Error(w, r, http.StatusBadRequest, "Not a plugin provider")
	return nil
}
