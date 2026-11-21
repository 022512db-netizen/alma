//go:build contract

package contract

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G1 (PLAN.md): Go reads the enabled-plugin set from the plugins directory
// and the database and decides "no plugin provider" without asking Node.
// Three cases, each with what /api/providers, /api/models and a turn see:
//
//   - no plugin, then only a UI plugin (it may hook, not register a
//     provider);
//   - a plugin enabled that registers a provider (a local fake plugin
//     whose provider points at mockllm);
//   - that plugin disabled, then enabled again, in the same session.
//
// The golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnPluginSet$' sh scripts/contract.sh node
//
// In go mode with the bridge trace on (ALMA_GO_BRIDGE_TRACE=1) and G1 on
// (no ALMA_NODE_GEN_PLUGIN_SET/_OWNER/_REGISTRY), the no-provider cases
// make no plugin-providers / plugin-models call to Node.
const g1PluginMain = `export async function activate(context) {
  const d = context.providers.register({
    id: 'mock', name: 'G1 Mock', authType: 'none', sdkType: 'openai-compatible',
    async isAuthenticated() { return true; },
    async getModels() { return [{ id: 'mock-g1', name: 'Mock G1', capabilities: { streaming: true, functionCalling: true } }]; },
    async getSDKConfig() { return { apiKey: 'g1-key', baseURL: 'BASEURL' }; },
  });
  return { dispose() { d.dispose(); } };
}
`

func g1SetInGo() bool {
	return ctServer() == "go" && os.Getenv("ALMA_NODE_GEN_PLUGIN_SET") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

func TestCtTurnPluginSet(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	dbModel := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, dbModel)
	ws := wsDial(t, "/ws/threads")
	var lines []string
	pid := ctPluginID("ct-g1")
	uiID := ctPluginID("ct-g1ui")
	norm := func(s string) string {
		return strings.NewReplacer(pid, "PID", uiID, "UIID", dbModel, "DBMODEL").Replace(s)
	}
	prov := "plugin:" + pid + ":mock"
	pluginModel := prov + ":mock-g1"

	// providers is what /api/providers and /api/models list for plugins:
	// every plugin provider's id (normalized; another test's would show).
	providers := func() string {
		var ids []string
		for _, p := range c.get("/api/providers").Want(200).Arr() {
			if dig(p, "type") == "plugin" {
				ids = append(ids, norm(str(dig(p, "id")))+" auth="+jsonStr(dig(p, "isAuthenticated"))+" avail="+g1ModelIDs(dig(p, "availableModels")))
			}
		}
		sort.Strings(ids)
		var ms []string
		for _, m := range c.get("/api/models").Want(200).Obj()["data"].([]any) {
			if dig(m, "providerType") == "plugin" {
				ms = append(ms, norm(str(dig(m, "providerId"))+":"+str(dig(m, "id"))))
			}
		}
		sort.Strings(ms)
		return "providers=[" + strings.Join(ids, ", ") + "] models=[" + strings.Join(ms, ", ") + "]"
	}
	waitProviders := func(want bool) {
		eventually(t, 20*time.Second, "plugin provider listed="+jsonStr(want), func() bool {
			return strings.Contains(string(c.get("/api/providers").Body), prov) == want
		})
	}
	// turn runs one turn on model and records how it ends.
	turn := func(name, model string) {
		tag := letterTag()
		llm.On(func(r *mockllm.Request) bool { return r.Stream && strings.Contains(r.LastUserText(), tag) },
			mockllm.Reply{Text: "g1 reply " + name})
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		mark := tfSend(ws, "generate_response", map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{},
			"userMessage": tfUser(tag + " hello"),
		})
		evs := turnEvents(t, ws, mark, tid)
		end := "none"
		for _, e := range evs {
			switch e["type"] {
			case "generation_completed", "generation_stopped":
				end = str(e["type"])
			case "generation_error":
				end = "generation_error " + norm(str(dig(e, "data", "error")))
			}
		}
		asked := 0
		for _, r := range llm.RequestsOf(mockllm.KindChat, mockllm.KindResponses) {
			if r.Stream && strings.Contains(r.LastUserText(), tag) {
				asked++
			}
		}
		var texts []string
		for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
			texts = append(texts, str(dig(m, "message", "role"))+":"+norm(strings.ReplaceAll(assistantText(m), tag, "TAG")))
		}
		lines = append(lines, "turn "+name+": "+end+" asked="+jsonStr(asked)+" rows="+strings.Join(texts, " | "))
	}
	// noNodeAsk checks that, from log offset from, Go asked Node for no
	// plugin list (go mode, G1 on, trace on).
	noNodeAsk := func(name string, from int) {
		if !g1SetInGo() {
			return
		}
		l := b24Log(t)
		if !strings.Contains(l, "[GoBridge] call") || from > len(l) {
			return // no bridge trace in this run
		}
		for _, p := range []string{"/__alma_go/plugin-providers", "/__alma_go/plugin-models"} {
			if n := strings.Count(l[from:], "[GoBridge] call POST "+p); n != 0 {
				t.Errorf("%s: Go asked Node %d time(s) for %s; its plugin set has no provider", name, n, p)
			}
		}
	}

	// outlastNodeWord waits past the 3s Node's last "empty" report is
	// believed for, so what follows rests on Go's own plugin set.
	outlastNodeWord := func() { time.Sleep(3500 * time.Millisecond) }

	// 1. No plugin, then a plugin that may not register a provider.
	outlastNodeWord()
	from := b25LogLen(t)
	lines = append(lines, "== no plugins", providers())
	turn("db-model", dbModel)
	noNodeAsk("no plugins", from)
	ctInstallPlugin(t, c, uiID, map[string]any{"type": "ui", "permissions": []any{"notifications"}}, "export async function activate() { return { dispose() {} }; }\n")
	outlastNodeWord()
	from = b25LogLen(t)
	lines = append(lines, "== ui plugin only", providers())
	turn("db-model", dbModel)
	lines = append(lines, providers())
	noNodeAsk("ui plugin only", from)

	// 2. A plugin that registers a provider.
	ctInstallPlugin(t, c, pid, map[string]any{"type": "provider", "permissions": []any{"providers:manage"}},
		strings.ReplaceAll(g1PluginMain, "BASEURL", llm.URL+"/v1"))
	waitProviders(true)
	lines = append(lines, "== provider plugin enabled", providers())
	turn("plugin-model", pluginModel)
	turn("db-model", dbModel)

	// 3. Disabled, then enabled again.
	c.post("/api/plugins/"+esc(pid)+"/disable", nil).Want(200)
	waitProviders(false)
	outlastNodeWord()
	from = b25LogLen(t)
	lines = append(lines, "== provider plugin disabled", providers())
	turn("db-model", dbModel)
	lines = append(lines, providers())
	noNodeAsk("provider plugin disabled", from)
	turn("plugin-model", pluginModel)

	c.post("/api/plugins/"+esc(pid)+"/enable", nil).Want(200)
	waitProviders(true)
	lines = append(lines, "== provider plugin enabled again", providers())
	turn("plugin-model", pluginModel)

	goldenCompare(t, "turn-plugin-set.golden.txt", lines)
}

func g1ModelIDs(v any) string {
	l, _ := v.([]any)
	var ids []string
	for _, m := range l {
		ids = append(ids, str(dig(m, "id")))
	}
	return strings.Join(ids, ",")
}
