package providers

import (
	"net/http"
	"strings"
)

// magpieAgentUA is the User-Agent a request to Magpie (a local model
// gateway) goes out with when it carries one of Magpie's gateway keys
// ("sk-magpie-…"): Alma's name first. Magpie tells apps apart by the token
// it gave each ("magpie-alma") or else by the User-Agent's first name, and
// Alma's requests name only the AI SDK, so an Alma Server on another
// machine, which reaches Magpie with a gateway key, was filed under another
// name (Discord: dalek). electron/magpie-agent.ts is the Node side.
func magpieAgentUA(h http.Header) (string, bool) {
	bearer := h.Get("Authorization")
	if len(bearer) > 7 && strings.EqualFold(bearer[:7], "bearer ") {
		bearer = bearer[7:]
	}
	keyed := false
	for _, k := range []string{bearer, h.Get("X-Api-Key"), h.Get("X-Goog-Api-Key")} {
		if strings.HasPrefix(strings.TrimSpace(k), "sk-magpie-") {
			keyed = true
			break
		}
	}
	if !keyed {
		return "", false
	}
	ua := strings.TrimSpace(h.Get("User-Agent"))
	if l := strings.ToLower(ua); l == "alma" || strings.HasPrefix(l, "alma/") || strings.HasPrefix(l, "alma ") {
		return "", false
	}
	if ua == "" {
		return "Alma", true
	}
	return "Alma " + ua, true
}
