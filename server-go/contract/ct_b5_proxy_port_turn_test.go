//go:build contract

package contract

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestB5ProxyPortTurn: turns with a manual proxy whose port is not an
// integer (network.proxy.port 8080.5 survives normalizeProxySettings).
//   - A non-loopback provider: Node's ProxyAgent cannot parse
//     http(s)://host:8080.5 and networkFetch fails with TypeError "Invalid
//     URL" (ERR_INVALID_URL) before any connection; Go's LLMFetch fails the
//     same way (providers.errInvalidProxyURL). The provider's host is
//     .invalid, so nothing is ever contacted.
//   - A loopback provider: neither process takes the proxy, so the turn runs.
//
// With ALMA_GO_TURNS=1 the go modes stream these turns in Go (b5:proxy-port
// is gone for http and https proxies; socks5 stays in Node).
// ALMA_NODE_PROXY_PORT=1 keeps every such turn in Node. The golden is
// recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestB5ProxyPortTurn sh scripts/contract.sh node
//	CT_RUN=TestB5ProxyPortTurn sh scripts/contract.sh go
//	ALMA_NODE_PROXY_PORT=1 CT_RUN=TestB5ProxyPortTurn sh scripts/contract.sh go
func TestB5ProxyPortTurn(t *testing.T) {
	c := newClient(t)
	var lines []string
	for _, typ := range []string{"http", "https"} {
		got := ctPatchSettingsUndo(t, c, map[string]any{"network": map[string]any{
			"proxy": map[string]any{"enabled": true, "type": typ, "host": "127.0.0.1", "port": 8080.5},
		}})
		if dig(got, "network", "proxy", "port") != 8080.5 || dig(got, "network", "proxy", "type") != typ {
			t.Fatalf("network.proxy not applied: %v", got["network"])
		}
		model := b6Provider(t, c, "custom", "http://ct-proxy-port.invalid/v1", "mock-b5-proxyport", nil)
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-b5-proxy-port "+typ), tid)
		i := indexOf(evs, 0, isType("generation_error"))
		if i < 0 {
			t.Fatalf("%s: no generation_error; types %v", typ, evTypes(evs))
		}
		lines = append(lines, typ+" generation_error error="+string(mustJSON(dig(evs[i], "data", "error")))+
			" details="+string(mustJSON(dig(evs[i], "data", "details"))))
		ids, rows := tfRows(t, c, tid)
		for _, id := range ids {
			row := rows[id]
			var parts []string
			ps, _ := dig(row, "message", "parts").([]any)
			for _, p := range ps {
				s := str(dig(p, "type"))
				if st := str(dig(p, "state")); st != "" {
					s += ":" + st
				}
				parts = append(parts, s)
			}
			lines = append(lines, typ+" row "+str(dig(row, "message", "role"))+" parts=["+strings.Join(parts, " ")+"] text="+string(mustJSON(assistantText(row))))
		}
	}

	// Loopback: the proxy is never taken.
	ctPatchSettingsUndo(t, c, map[string]any{"network": map[string]any{
		"proxy": map[string]any{"enabled": true, "type": "http", "host": "127.0.0.1", "port": 8080.5},
	}})
	llm := ctLLM(t)
	model := b6Provider(t, c, "custom", llm.URL+"/v1", "mock-b5-proxyport-loop", nil)
	first, second, follow := b5ToolTurn(t, c, llm, model, mockllm.KindChat, "ct-b5-proxy-port-loop")
	for i, r := range []mockllm.Request{first, second, follow} {
		if r.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer ct-key" {
			t.Fatalf("loopback request %d: %s headers=%v", i, r.Path, r.Header)
		}
	}
	goldenCompare(t, "b5-proxy-port-turn.golden.txt", lines)
}
