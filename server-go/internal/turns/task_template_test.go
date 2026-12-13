package turns

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/subagentprompt"
)

func TestStatelessResponsesOptions(t *testing.T) {
	cases := []struct {
		typ, model, want string
	}{
		{"openai", "gpt-4o", `{"openai":{"include":["reasoning.encrypted_content"],"reasoningSummary":"auto","store":false}}`},
		{"copilot", "claude-x", `{"copilot":{"store":false}}`},
		{"copilot", "gpt-5", `{"copilot":{"include":["reasoning.encrypted_content"],"reasoningSummary":"auto","store":false}}`},
		{"copilot", "gpt-5.1", `{"copilot":{"include":["reasoning.encrypted_content"],"reasoningSummary":"auto","store":false,"textVerbosity":"low"}}`},
		{"copilot", "gpt-5-mini", `{"copilot":{"include":["reasoning.encrypted_content"],"reasoningSummary":"auto","store":false}}`},
		{"custom", "gpt-5", `null`},
		{"anthropic", "claude", `null`},
	}
	for _, c := range cases {
		b, _ := json.Marshal(statelessResponsesOptions(c.typ, c.model))
		if string(b) != c.want {
			t.Errorf("%s/%s: %s, want %s", c.typ, c.model, b, c.want)
		}
	}
}

func templateTurn(env *TaskTemplateEnv) *turn {
	vis := true
	cw := 200000.0
	p := &nodebridge.TurnPrepareResponse{
		ThreadID: "th1", ProviderID: "p1", ModelID: "m1",
		Provider:            &nodebridge.TurnProvider{ID: "p1", Name: "P", Type: "openai"},
		AutoCompactSettings: json.RawMessage(`{"enabled":true,"threshold":80,"keepRecentMessages":4}`),
		ContextWindow:       &cw,
		TurnVisionInput:     &vis,
		OverflowDir:         "/tmp/of",
		NativeTools: &nodebridge.TurnNativeTools{
			Root: "/w",
			Skills: &nodebridge.TurnNativeSkills{
				List: []nodebridge.TurnNativeSkill{
					{ID: "a", Name: "alpha", Enabled: true},
					{ID: "h", Name: "herdr", Enabled: true},
					{ID: "z", Name: "zed", Enabled: false},
				},
				Allow: &[]string{"a"},
			},
		},
	}
	r := &Runner{}
	if env != nil {
		r.TaskTemplateEnv = func(context.Context) (*TaskTemplateEnv, error) { return env, nil }
	}
	tr := &turn{r: r, p: p}
	tr.builtModelID, tr.builtModelProvider = "m1", "openai.responses"
	return tr
}

// herdr is offered to the chat but not to a Task subagent: it was handed its
// task already (skillsManager.subagentSplit; Discord: Okamitimo233).
func TestGoTaskTemplateLeavesHandoffSkillsOut(t *testing.T) {
	env := &TaskTemplateEnv{MaxSteps: 1, Offered: func(string) (bool, bool) { return true, true }}
	tpl, why := templateTurn(env).goTaskTemplate(context.Background())
	if why != "" {
		t.Fatalf("not built: %s", why)
	}
	sk := tpl["skills"].(map[string]any)
	if !reflect.DeepEqual(sk["enabled"], []string{"a"}) || !reflect.DeepEqual(sk["unoffered"], []string{"h"}) {
		t.Errorf("skills %v", sk)
	}
}

func TestGoTaskTemplate(t *testing.T) {
	env := &TaskTemplateEnv{PTC: false, MaxSteps: 42, Offered: func(name string) (bool, bool) {
		if name == "herdr" {
			return false, true
		}
		return true, false
	}}
	tpl, why := templateTurn(env).goTaskTemplate(context.Background())
	if why != "" {
		t.Fatalf("not built: %s", why)
	}
	if tpl["maxSteps"] != 42 {
		t.Errorf("maxSteps %v", tpl["maxSteps"])
	}
	if _, ok := tpl["runScript"]; ok {
		t.Errorf("runScript with PTC off")
	}
	sk := tpl["skills"].(map[string]any)
	if !reflect.DeepEqual(sk["enabled"], []string{"a"}) || !reflect.DeepEqual(sk["unoffered"], []string{"h"}) {
		t.Errorf("skills %v", sk)
	}
	gf := tpl["goFinish"].(map[string]any)
	if gf["model"] != "m1" || gf["providerId"] != "openai.responses" || gf["usageModel"] != "p1:m1" {
		t.Errorf("goFinish %v", gf)
	}
	c := tpl["compact"].(map[string]any)
	if c["contextWindow"] != 200000.0 || c["threshold"] != 80.0 || c["keepRecent"] != 4.0 {
		t.Errorf("compact %v", c)
	}
	base := tpl["base"].(map[string]any)
	sub := base["nativeTools"].(*nodebridge.TurnNativeTools)
	if sub.Skills == nil || sub.Skills.Allow != nil || sub.Root != "/w" {
		t.Errorf("sub native config %+v", sub)
	}
	if base["providerOptions"] == nil || base["visionInput"] != true || base["overflowDir"] != "/tmp/of" {
		t.Errorf("base %v", base)
	}
	tools := tpl["tools"].(map[string]any)
	tokens := tpl["tokens"].(map[string]any)
	for _, typ := range subagentprompt.ToolSetTypes() {
		if _, ok := tokens[typ]; !ok {
			t.Errorf("no tokens for %s", typ)
		}
	}
	if r, ok := tools["Read"].(map[string]any); ok {
		n, _ := r["native"].(map[string]any)
		if n["kind"] != "Read" {
			t.Errorf("Read native %v", r)
		}
	}
	if b, ok := tools["Bash"].(map[string]any); ok {
		if _, native := b["native"]; native {
			t.Errorf("Bash native without a bash config: %v", b)
		}
	}

	// PTC on: run_script and higher token counts.
	env.PTC = true
	tpl2, why := templateTurn(env).goTaskTemplate(context.Background())
	if why != "" {
		t.Fatalf("not built (PTC): %s", why)
	}
	rs, _ := tpl2["runScript"].(map[string]any)
	if rs["name"] != "run_script" || rs["type"] != "function" || rs["description"] != nil {
		t.Errorf("runScript %v", rs)
	}
	for typ, n := range tpl2["tokens"].(map[string]any) {
		if before, _ := tokens[typ].(float64); before > 1 && n.(float64) <= before {
			t.Errorf("%s: tokens %v with run_script, %v without", typ, n, before)
		}
	}
}

func TestGoTaskTemplateSkips(t *testing.T) {
	env := &TaskTemplateEnv{MaxSteps: 100}
	for name, mod := range map[string]func(*turn){
		"no env":       func(tr *turn) { tr.r.TaskTemplateEnv = nil },
		"remote":       func(tr *turn) { tr.p.NativeTools.Remote = &nodebridge.TurnNativeRemote{} },
		"aihubmix":     func(tr *turn) { tr.p.Provider.Type = "aihubmix" },
		"no model":     func(tr *turn) { tr.builtModelID = "" },
		"other model":  func(tr *turn) { tr.builtModelID = "m2" },
		"no window":    func(tr *turn) { tr.p.ContextWindow = nil },
		"no skills":    func(tr *turn) { tr.p.NativeTools.Skills = nil },
		"no workspace": func(tr *turn) { tr.p.NativeTools.Root = "" },
	} {
		tr := templateTurn(env)
		mod(tr)
		if _, why := tr.goTaskTemplate(context.Background()); why == "" {
			t.Errorf("%s: built", name)
		}
	}
	// Compaction off: a different model is fine (no compact block).
	tr := templateTurn(env)
	tr.p.AutoCompactSettings = json.RawMessage(`{"enabled":false}`)
	tr.builtModelID = "m2"
	tpl, why := tr.goTaskTemplate(context.Background())
	if why != "" {
		t.Fatalf("compaction off: %s", why)
	}
	if _, ok := tpl["compact"]; ok {
		t.Errorf("compact with compaction off")
	}
}

func TestTemplateCompare(t *testing.T) {
	var node, goV any
	json.Unmarshal([]byte(`{"base":{"provider":{"id":"p","baseURL":"","x":null},"h":{}},"tools":{"Read":{"builtin":"Read"}},"n":1}`), &node)
	json.Unmarshal([]byte(`{"base":{"provider":{"id":"p"},"h":{}},"tools":{"Read":{"builtin":"Read"}},"n":1}`), &goV)
	if d := templateDiff(templateCanonical(node, ""), templateCanonical(goV, ""), ""); d != "" {
		t.Errorf("differs: %s", d)
	}
	json.Unmarshal([]byte(`{"base":{"provider":{"id":"p"},"h":{}},"tools":{"Read":{"builtin":"Read2"}},"n":1}`), &goV)
	d := templateDiff(templateCanonical(node, ""), templateCanonical(goV, ""), "")
	if !strings.HasPrefix(d, ".tools.Read.builtin:") {
		t.Errorf("diff %q", d)
	}
}
