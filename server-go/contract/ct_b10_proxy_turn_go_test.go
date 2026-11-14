//go:build contract

package contract

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// B10: network.proxy type "system". Node routes provider traffic through
// the proxy Chromium reports per host (SystemProxyDispatcher); a Go turn's
// provider fetch asks Node for the same answer (/__alma_go/turn/resolve-proxy).
// The mock LLM is loopback, which never takes a proxy in either process, so
// this checks that such a turn runs the same in every mode — with
// ALMA_GO_TURNS=1 the go modes stream it in Go instead of keeping it in Node
// (b5:system-proxy, gone). The proxy routing itself is unit-tested
// (providers TestLLMFetchSystemProxy, network-system-proxy.test.ts).
func TestB10SystemProxyTurn(t *testing.T) {
	c := newClient(t)
	got := ctPatchSettingsUndo(t, c, map[string]any{"network": map[string]any{
		"proxy": map[string]any{"enabled": true, "type": "system"},
	}})
	if dig(got, "network", "proxy", "type") != "system" || dig(got, "network", "proxy", "enabled") != true {
		t.Fatalf("network.proxy not applied: %v", got["network"])
	}
	llm := ctLLM(t)
	model := b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-b10-sysproxy", nil)
	first, second, follow := b5ToolTurn(t, c, llm, model, mockllm.KindChat, "ct-b10-sysproxy")
	for i, r := range []mockllm.Request{first, second, follow} {
		if r.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer ct-key" {
			t.Fatalf("request %d: %s headers=%v", i, r.Path, r.Header)
		}
	}
}
