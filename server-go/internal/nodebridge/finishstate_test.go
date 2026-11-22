package nodebridge

import (
	"encoding/json"
	"strings"
	"testing"
)

// G7 step 5: the finish state's bytes (go-prepare.ts goFinishStateFromWire).
func TestFinishStateBytes(t *testing.T) {
	yes, noSkills := true, []string(nil)
	for _, c := range []struct {
		name string
		p    TurnPrepareResponse
		want string
	}{
		{"bare", TurnPrepareResponse{ProviderID: "p", ModelID: "m"},
			`{"providerId":"p","modelId":"m","systemPrompt":"","turnStartedAtMs":0,"generationRequestedAt":0,"autoCompactSettings":null,"uiMessageIds":[],"effectiveToolKeys":[],"effectiveSkillIds":[],"usedMemories":[],"provider":null,"turnVisionInput":null,"toolCatalog":[]}`},
		{"full", TurnPrepareResponse{ProviderID: "p", ModelID: "m", SystemPrompt: "sys", TurnStartedAtMs: 1.5, GenerationRequestedAtMs: 1700000000123.25,
			AutoCompactSettings: json.RawMessage(`{"enabled":true}`), UIMessagesForCompaction: json.RawMessage(`[{"id":"u1","role":"user"},{"id":"a1"}]`),
			EffectiveToolKeys: []string{"Bash"}, EffectiveSkillIDs: []string{"s"}, UsedMemories: json.RawMessage(`[{"id":"m1","content":"c"}]`),
			Provider: &TurnProvider{ID: "p", Type: "openai", Enabled: true}, TurnVisionInput: &yes,
			Tools: []TurnTool{{Name: "Bash"}, {Name: "Read"}}, NativeTools: &TurnNativeTools{Skills: &TurnNativeSkills{Allow: &noSkills}}},
			`{"providerId":"p","modelId":"m","systemPrompt":"sys","turnStartedAtMs":1.5,"generationRequestedAt":1700000000123.25,"autoCompactSettings":{"enabled":true},"uiMessageIds":["u1","a1"],"effectiveToolKeys":["Bash"],"effectiveSkillIds":["s"],"usedMemories":[{"id":"m1","content":"c"}],"provider":{"id":"p","type":"openai","enabled":true,"hasCustomHeaders":false},"turnVisionInput":true,"toolCatalog":["Bash","Read"],"skillAllow":[]}`},
		{"any skill", TurnPrepareResponse{NativeTools: &TurnNativeTools{Skills: &TurnNativeSkills{}}, Tools: []TurnTool{{Name: "Skill"}}},
			`{"providerId":"","modelId":"","systemPrompt":"","turnStartedAtMs":0,"generationRequestedAt":0,"autoCompactSettings":null,"uiMessageIds":[],"effectiveToolKeys":[],"effectiveSkillIds":[],"usedMemories":[],"provider":null,"turnVisionInput":null,"toolCatalog":["Skill"],"skillAllow":null}`},
		{"null memories", TurnPrepareResponse{UsedMemories: json.RawMessage(`null`)},
			`{"providerId":"","modelId":"","systemPrompt":"","turnStartedAtMs":0,"generationRequestedAt":0,"autoCompactSettings":null,"uiMessageIds":[],"effectiveToolKeys":[],"effectiveSkillIds":[],"usedMemories":[],"provider":null,"turnVisionInput":null,"toolCatalog":[]}`},
	} {
		b, err := json.Marshal(FinishStateFrom(&c.p))
		if err != nil || string(b) != c.want {
			t.Errorf("%s: %s %v\nwant %s", c.name, b, err, c.want)
		}
	}
	st := FinishStateFrom(&TurnPrepareResponse{})
	st.UIMessageIDs = nil // a steering fold ran: not known
	if b, _ := json.Marshal(st); !strings.Contains(string(b), `"uiMessageIds":null`) {
		t.Errorf("unknown ids: %s", b)
	}
	b, _ := json.Marshal(TurnFinishRequest{TurnID: "g"})
	if string(b) != `{"turnId":"g"}` {
		t.Errorf("no state: %s", b)
	}
}

// G7 step 5, group 3: the step and finalize posts' state bytes.
func TestStepStateBytes(t *testing.T) {
	b, _ := json.Marshal(TurnTraceRequest{TurnID: "g", State: &TurnStepState{ModelID: "m"}})
	if string(b) != `{"turnId":"g","state":{"modelId":"m"}}` {
		t.Errorf("step: %s", b)
	}
	b, _ = json.Marshal(TurnTraceRequest{TurnID: "g", State: &TurnStepState{ModelID: "m", SystemHash: "h"}})
	if !strings.Contains(string(b), `"state":{"modelId":"m","systemHash":"h"}`) {
		t.Errorf("step hash: %s", b)
	}
	b, _ = json.Marshal(TurnFinalizeRequest{TurnID: "g", ToolCallIDs: []string{}, State: FinishStateFrom(&TurnPrepareResponse{ModelID: "m"})})
	if !strings.Contains(string(b), `"state":{"providerId":"","modelId":"m"`) {
		t.Errorf("finalize: %s", b)
	}
	b, _ = json.Marshal(TurnFinalizeRequest{TurnID: "g", ToolCallIDs: []string{}})
	if string(b) != `{"turnId":"g","toolCallIds":[]}` {
		t.Errorf("finalize, no state: %s", b)
	}
}
