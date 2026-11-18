//go:build contract

package contract

import (
	"sort"
	"strings"
	"testing"
)

// TestB5NoBaseURLTurn: turns on a custom provider with no baseURL (the row's
// base_url is NULL: createProvider stores ” as null).
//   - openai-chat: createOpenAICompatible's url() is new URL(`${baseURL}${path}`)
//     ("undefined/chat/completions"), a TypeError "Invalid URL"
//     (ERR_INVALID_URL) before any fetch; Go's turn fails the same way
//     (providers.ErrInvalidURL) and sends nothing. useMaxCompletionTokens
//     changes nothing.
//   - anthropic: createAnthropic({baseURL: undefined}) asks
//     https://api.anthropic.com/v1; openai-responses: createOpenAI({baseURL:
//     null}) asks https://api.openai.com/v1. A fake http proxy refuses those
//     CONNECTs, so nothing leaves the machine; the golden pins the hosts
//     each process asked for and that the turn ends in a generation_error.
//
// With ALMA_GO_TURNS=1 the go modes stream these turns in Go
// (b5:custom-no-base-url is gone); ALMA_NODE_CUSTOM_NO_BASE_URL=1 keeps them
// in Node. The golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestB5NoBaseURLTurn sh scripts/contract.sh node
//	CT_RUN=TestB5NoBaseURLTurn sh scripts/contract.sh go
//	ALMA_NODE_CUSTOM_NO_BASE_URL=1 CT_RUN=TestB5NoBaseURLTurn sh scripts/contract.sh go
func TestB5NoBaseURLTurn(t *testing.T) {
	c := newClient(t)
	var lines []string
	turn := func(label, model string) map[string]any {
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "ct-b5-no-base "+label), tid)
		i := indexOf(evs, 0, isType("generation_error"))
		if i < 0 {
			t.Fatalf("%s: no generation_error; types %v", label, evTypes(evs))
		}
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
			lines = append(lines, label+" row "+str(dig(row, "message", "role"))+" parts=["+strings.Join(parts, " ")+"] text="+string(mustJSON(assistantText(row))))
		}
		return evs[i]
	}

	// openai-chat: no request at all, so no proxy is needed.
	for _, leg := range []struct {
		label string
		extra map[string]any
	}{
		{"openai-chat", map[string]any{"apiFormat": "openai-chat"}},
		{"openai-chat max-completion-tokens", map[string]any{"apiFormat": "openai-chat", "useMaxCompletionTokens": true}},
	} {
		model := b6Provider(t, c, "custom", "", "mock-b5-nobase", leg.extra)
		ev := turn(leg.label, model)
		lines = append(lines, leg.label+" generation_error error="+string(mustJSON(dig(ev, "data", "error")))+
			" details="+string(mustJSON(dig(ev, "data", "details"))))
	}

	// anthropic / openai-responses: the SDK's default host, refused by the proxy.
	fp := ctStartFakeProxy(t)
	ctUseFakeProxy(t, c, fp)
	for _, leg := range []struct{ label, format string }{
		{"anthropic", "anthropic"},
		{"openai-responses", "openai-responses"},
	} {
		before := len(fp.Targets())
		model := b6Provider(t, c, "custom", "", "mock-b5-nobase", map[string]any{"apiFormat": leg.format})
		ev := turn(leg.label, model)
		lines = append(lines, leg.label+" generation_error error="+string(mustJSON(dig(ev, "data", "error")))+
			" details="+string(mustJSON(dig(ev, "data", "details"))))
		seen := map[string]bool{}
		for _, x := range fp.Targets()[before:] {
			seen[x] = true
		}
		var hosts []string
		for h := range seen {
			hosts = append(hosts, h)
		}
		sort.Strings(hosts)
		lines = append(lines, leg.label+" asked "+strings.Join(hosts, " "))
	}
	goldenCompare(t, "b5-no-base-url-turn.golden.txt", lines)
}
