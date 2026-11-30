//go:build e2e

package app

// An agent's AskUserQuestion stands in its chat as Alma's chat draws one:
// the question and the choice made, not a tool call among "1 other step".

import (
	"encoding/json"
	"testing"
)

func hdcAskFixture(fx *hdcFixture) {
	q1 := "Windows 代码签名证书要以谁的身份购买？"
	q2 := "选哪家？证书私钥只能放在 HSM 或云端。"
	opts := func(labels ...string) []any {
		var out []any
		for _, l := range labels {
			out = append(out, map[string]any{"label": l, "description": l + " 的说明"})
		}
		return out
	}
	items := []any{
		map[string]any{"id": "u1", "kind": "user", "text": "请帮忙买一下 Windows 软件的数字签名。", "time": "2026-11-30T06:40:00Z"},
		map[string]any{"id": "t0", "kind": "tool", "time": "2026-11-30T06:40:10Z", "tool": map[string]any{
			"id": "t0", "name": "Bash", "summary": "ls .github/workflows", "done": true, "hasResult": true, "result": "release.yml",
			"input": map[string]any{"command": "ls .github/workflows"}}},
		map[string]any{"id": "a1", "kind": "assistant", "text": "在购买任何东西之前，我需要你先做几个选择。", "time": "2026-11-30T06:41:00Z"},
		map[string]any{"id": "t1", "kind": "tool", "time": "2026-11-30T06:41:10Z", "tool": map[string]any{
			"id": "t1", "name": "AskUserQuestion", "summary": "", "done": true, "hasResult": true,
			"result": `Your questions have been answered: "` + q1 + `"="个人（你本人）", "` + q2 + `"="SSL.com eSigner (Recommended)". You can now continue with these answers in mind.`,
			"input": map[string]any{"questions": []any{
				map[string]any{"question": q1, "header": "签名主体", "multiSelect": false, "options": opts("个人（你本人）", "中国大陆公司", "美国/欧盟/英国/加拿大公司")},
				map[string]any{"question": q2, "header": "供应商", "multiSelect": false, "options": opts("SSL.com eSigner (Recommended)", "Certum 开源证书", "Azure Artifact Signing")},
			}}}},
		map[string]any{"id": "a2", "kind": "assistant", "text": "好，按个人身份买 SSL.com eSigner。", "time": "2026-11-30T06:42:00Z"},
	}
	var chat map[string]any
	json.Unmarshal(fx.Chats["p2"], &chat)
	chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
	fx.Chats["p2"], _ = json.Marshal(chat)
}

func TestE2EHdcAskUserQuestion(t *testing.T) {
	hdcE2EFixture = hdcAskFixture
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, false)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "p2 transcript", func() bool { return tt.HasText("好，按个人身份买 SSL.com eSigner。") })
	e.until(t, "the question card", func() bool { return tt.HasText("个人（你本人）") && tt.HasText("1/2") })
	if tt.HasText("1 other step") || tt.HasText("AskUserQuestion") {
		t.Fatalf("the question is still a folded tool call; texts: %v", tt.Texts())
	}
	shot(t, tt, "hdc-ask-1")
	if err := tt.Click("Go to question 2"); err != nil {
		t.Fatalf("%v; texts: %v", err, tt.Texts())
	}
	e.idle(400 * 1e6)
	if !tt.HasText("SSL.com eSigner (Recommended)") || !tt.HasText("2/2") {
		t.Fatalf("question 2 not shown; texts: %v", tt.Texts())
	}
	shot(t, tt, "hdc-ask-2")
}
