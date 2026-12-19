package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// The bot editor's Channels: the chats that belong to the bot (their
// messages continue its DM thread), bound from the chats Alma knows and
// unbound in place (X: Ari_Yin_).
func TestBotsChannelBindings(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	bound := `[{"platform":"feishu","chatId":"oc_1","name":"产品群"}]`
	sh := newSettingsHarnessWith(t, "bots", 2400, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/api/bots":
			mu.Lock()
			ch := bound
			mu.Unlock()
			w.Write([]byte(`{"bots":[{"id":"mira","slug":"mira","name":"Mira","enabled":true,"dmThreadId":"dm_mira","channels":` + ch + `},{"id":"kai","slug":"kai","name":"Kai","enabled":true,"channels":[{"platform":"weixin","chatId":"wx_1","name":"Yin"}]}],"proposals":[]}`))
			return true
		case r.URL.Path == "/api/groups/targets":
			w.Write([]byte(`{"targets":[{"targetKind":"team_channel","platform":"team","targetId":"t1","targetName":"General"},
				{"targetKind":"external_group","platform":"feishu","targetId":"oc_1","targetName":"产品群"},
				{"targetKind":"external_group","platform":"telegram","targetId":"42","targetName":"Me"},
				{"targetKind":"external_group","platform":"weixin","targetId":"wx_1","targetName":"Yin"}],
				"memberships":[],"bindings":[{"platform":"feishu","chatId":"oc_1","name":"产品群","botId":"mira"},{"platform":"weixin","chatId":"wx_1","name":"Yin","botId":"kai"}]}`))
			return true
		case strings.HasSuffix(r.URL.Path, "/channels"):
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(body))
			if r.Method == http.MethodDelete {
				bound = `[]`
			}
			mu.Unlock()
			w.Write([]byte(`{"id":"mira","slug":"mira","name":"Mira","enabled":true}`))
			return true
		}
		return false
	})
	sh.a.botsRefresh()
	sh.frames(40)

	for _, s := range []string{"Channels", "[Feishu] 产品群", "Unbind", "+ [Telegram] Me", "+ [WeChat] Yin · Kai", "Add by chat ID…"} {
		if !sh.tt.HasText(s) {
			t.Errorf("missing %q\ntexts: %q", s, sh.tt.Texts())
		}
	}
	// A bound chat is not offered again, nor is a Team channel: like the
	// Team channel they show only in Group Chats' join list, while an
	// unbound chat shows in both.
	once := len(sh.tt.FindAll("+ [Team] General"))
	if n := len(sh.tt.FindAll("+ [Feishu] 产品群")); once == 0 || n != once {
		t.Errorf("Mira's own chat offered to bind: %d vs %d", n, once)
	}
	if n := len(sh.tt.FindAll("+ [Telegram] Me")); n != 2*once {
		t.Errorf("an unbound chat: %d, want %d", n, 2*once)
	}
	artThumbShot(t, sh.tt, "bots-channels-en")

	i18n.SetLanguage("zh-CN")
	sh.frames(4)
	for _, s := range []string{"渠道", "[飞书] 产品群", "解除绑定", "+ [Telegram] Me", "按会话 ID 添加…"} {
		if !sh.tt.HasText(s) {
			t.Errorf("zh missing %q\ntexts: %q", s, sh.tt.Texts())
		}
	}
	artThumbShot(t, sh.tt, "bots-channels-zh")
	i18n.SetLanguage("en")
	sh.frames(4)

	sh.click(t, "+ [WeChat] Yin · Kai")
	sh.frames(20)
	sh.click(t, "Unbind")
	sh.frames(20)
	sh.click(t, "Add by chat ID…")
	sh.frames(4)
	if !sh.tt.HasText("Bind") {
		t.Fatalf("manual entry did not open: %q", sh.tt.Texts())
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("calls %q", calls)
	}
	var body map[string]any
	parts := strings.SplitN(calls[0], " ", 3)
	if parts[0] != "POST" || parts[1] != "/api/bots/mira/channels?" || json.Unmarshal([]byte(parts[2]), &body) != nil ||
		body["platform"] != "weixin" || body["chatId"] != "wx_1" || body["name"] != "Yin" {
		t.Errorf("bind call %q", calls[0])
	}
	if !strings.HasPrefix(calls[1], "DELETE /api/bots/mira/channels?chatId=oc_1&platform=feishu") {
		t.Errorf("unbind call %q", calls[1])
	}
}
