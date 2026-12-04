package poppy

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
)

// UCP platform profile (Poppy UCP extension 3, UCP "Platform Advertisement
// on Request"). Alma's identity service publishes one profile per UCP
// version Alma speaks, at {signer}/ucp/{version}.json. Every request to a
// Company's UCP service names the profile for the version both sides
// speak: in the UCP-Agent header and, for an MCP tools/call, in
// arguments.meta["ucp-agent"] — the same URL in each (extension 4).

// ucpVersions are the UCP versions Alma has a platform profile for,
// newest first; the identity service's UCP_VERSIONS lists the same.
var ucpVersions = []string{"2026-08-25"}

// selectUCPVersion is the newest version Alma speaks that the business
// does: its current ucp.version or one of its supported_versions.
func selectUCPVersion(current string, supported map[string]string) string {
	for _, v := range ucpVersions {
		if v == current {
			return v
		}
		if _, ok := supported[v]; ok {
			return v
		}
	}
	return ""
}

// ucpProfile is the platform profile URL to send with a request to u, or
// "" when u isn't one of the Company's UCP services or no version is shared.
// Callers have run loadUCP (match does).
func (s *Service) ucpProfile(c *Company, u *url.URL) string {
	target := strings.TrimSuffix(bare(u), "/")
	s.mu.Lock()
	eps, version := c.ucp, c.ucpVersion
	s.mu.Unlock()
	if version == "" || !slices.ContainsFunc(eps, func(ep string) bool {
		return target == ep || strings.HasPrefix(target, ep+"/")
	}) {
		return ""
	}
	return s.signerURL() + "/ucp/" + version + ".json"
}

// ucpAgentHeader is UCP-Agent as an RFC 8941 dictionary.
func ucpAgentHeader(profile string) string {
	return `profile="` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(profile) + `"`
}

// withUCPMeta sets arguments.meta["ucp-agent"].profile on each JSON-RPC
// tools/call in body (one message or a batch), keeping the rest of meta.
// Anything else comes back unchanged.
func withUCPMeta(body []byte, profile string) []byte {
	var one map[string]any
	if json.Unmarshal(body, &one) == nil {
		if !setUCPMeta(one, profile) {
			return body
		}
		if out, err := json.Marshal(one); err == nil {
			return out
		}
		return body
	}
	var batch []any
	if json.Unmarshal(body, &batch) != nil {
		return body
	}
	changed := false
	for _, m := range batch {
		if msg, ok := m.(map[string]any); ok && setUCPMeta(msg, profile) {
			changed = true
		}
	}
	if !changed {
		return body
	}
	if out, err := json.Marshal(batch); err == nil {
		return out
	}
	return body
}

func setUCPMeta(msg map[string]any, profile string) bool {
	if m, _ := msg["method"].(string); m != "tools/call" {
		return false
	}
	params, ok := msg["params"].(map[string]any)
	if !ok {
		return false
	}
	args, ok := params["arguments"].(map[string]any)
	if !ok {
		if params["arguments"] != nil {
			return false
		}
		args = map[string]any{}
		params["arguments"] = args
	}
	meta, ok := args["meta"].(map[string]any)
	if !ok {
		meta = map[string]any{}
		args["meta"] = meta
	}
	meta["ucp-agent"] = map[string]any{"profile": profile}
	return true
}
