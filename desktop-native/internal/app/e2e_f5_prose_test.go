//go:build e2e

package app

// f5: the assistant's prose as one calm page — the inline-code pill, code
// blocks as one surface with a small language label and a hover copy
// button, the table's toolbar floating on hover, one vertical rhythm —
// in Alma's chat and in a herdr chat's reply.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const f5Reply = "以后要取，直接在终端跑：\n\n" +
	"```bash\nsecurity find-generic-password -s \"alma-signing.keychain-db\" -w\n```\n\n" +
	"想让它顺手灌进环境变量：\n\n" +
	"```bash\nexport ALMA_SIGNING_KEYCHAIN_PASS=\"$(security find-generic-password -s alma-signing.keychain-db -w)\"\n```\n\n" +
	"### ⚠️ HQ 那边没写进去\n\n" +
	"我试了 三 种办法，全军覆没 😿：\n\n" +
	"| 尝试 | 结果 |\n| --- | --- |\n" +
	"| 直接 `add-generic-password` → login.keychain | `User interaction is not allowed` |\n" +
	"| 直接 `add-generic-password` → alma-signing.keychain-db | 同上 |\n" +
	"| 套一层 `osascript do shell script`（模拟 GUI） | 同上 |\n\n" +
	"原因：SSH 会话没有 GUI 的 security session，macOS 不允许在非交互会话里往钥匙串新建条目（读旧条目倒是可以）。这不是密码错，是系统权限墙。\n\n" +
	"**你在 HQ 上开个 Terminal.app（GUI 里那个），粘这一行就好：**\n\n" +
	"```bash\nsecurity add-generic-password -a \"alma-signing\" -s \"alma-signing.keychain-db\" \\\n" +
	"  -l \"Alma code signing keychain password\" -p \"alma-signing-xrxxrkdc\" -U \\\n" +
	"  ~/Library/Keychains/login.keychain-db\n```\n\n" +
	"跑完 HQ 上也能 `security find-generic-password -s alma-signing.keychain-db -w` 取了。\n\n" +
	"### 📝 记忆\n\n" +
	"我在今天的日记里记了一条「密码存哪儿了 + 怎么取」，**明文密码本身没写进记忆文件**（只写位置，避免明文落盘）。\n\n" +
	"要不要我也在本机 keychain 里再存一份 `ALMA_SIGNING_KEYCHAIN_PASS` 用途的别名项，或者顺手帮你在 HQ 的 `~/.zshrc` 加个从钥匙串自动读的函数？"

func TestE2EF5Prose(t *testing.T) {
	b, _ := json.Marshal(map[string]any{"threads": []any{
		polThread("f5-prose", "查找 alma-signing.keychain", [][2]string{{"钥匙串密码存哪儿了？", f5Reply}}),
	}})
	a, p, tt, _ := msgE2EStart(t, string(b))
	defer a.Close()
	tt.SetSize(1800, 900)
	polSetTree(a, "ui", "chatWidth", "standard")
	for _, scheme := range []string{"light", "dark"} {
		polScheme(a, tt, scheme)
		polOpen(t, a, p, tt, "f5-prose", 2)
		ts := a.states["f5-prose"]
		ts.list.ScrollTo(1, ui.End)
		tt.Advance(600 * time.Millisecond)
		p1Shot(t, a, p, tt, "f6-prose-"+scheme)
		// The reply's top: the code blocks, the heading and the table.
		ts.list.ScrollTo(1, ui.Start)
		tt.Advance(600 * time.Millisecond)
		p1Shot(t, a, p, tt, "f6-prose-top-"+scheme)
		// Hover the table, then the first code block: their controls.
		if r, ok := tt.Find("尝试"); ok {
			tt.Move(r.X, r.Y+r.H/2)
			tt.Advance(400 * time.Millisecond)
			if _, ok := tt.Find("Copy table"); !ok {
				t.Errorf("%s: no table toolbar on hover", scheme)
			}
			p1Shot(t, a, p, tt, "f6-prose-table-hover-"+scheme)
		} else {
			t.Errorf("%s: no table: %v", scheme, tt.Texts())
		}
		if rs := tt.FindAll("bash"); len(rs) > 0 {
			// The label sits at the block's top right, hidden at rest.
			r := rs[0]
			tt.Move(r.X-200, r.Y+r.H+4)
			tt.Advance(400 * time.Millisecond)
			if _, ok := tt.Find("Copy code"); !ok {
				t.Errorf("%s: no copy button on hover", scheme)
			}
			p1Shot(t, a, p, tt, "f6-prose-code-hover-"+scheme)
		} else {
			t.Errorf("%s: no language label", scheme)
		}
		tt.Move(900, 20)
		tt.Advance(400 * time.Millisecond)
	}
}

// TestE2EF5HdcProse: the same reply in a herdr chat.
func TestE2EF5HdcProse(t *testing.T) {
	for _, dark := range []bool{false, true} {
		hdcE2EFixture = func(fx *hdcFixture) {
			var chat map[string]any
			_ = json.Unmarshal(fx.Chats["p2"], &chat)
			page, _ := chat["page"].(map[string]any)
			page["items"] = []any{
				map[string]any{"id": "u1", "kind": "user", "text": "钥匙串密码存哪儿了？", "time": "2026-11-02T09:00:00Z"},
				map[string]any{"id": "a1", "kind": "assistant", "text": f5Reply, "time": "2026-11-02T09:01:00Z"},
			}
			fx.Chats["p2"], _ = json.Marshal(chat)
		}
		t.Cleanup(func() { hdcE2EFixture = nil })
		e := hdcE2ESetup(t, dark)
		e.tt.SetSize(1800, 900)
		e.cur = "p2"
		e.tt.Frame()
		e.until(t, "reply", func() bool { return e.tt.HasText("同上") })
		e.tt.Move(900, 5)
		e.idle(1200 * time.Millisecond)
		shot(t, e.tt, "f6-hdc-prose-"+artScheme(dark))
	}
}
