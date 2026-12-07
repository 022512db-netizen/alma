package weixin

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// G45: with Start set (the bot's lifecycle is Go's) the QR login, its
// confirmed scan and the logout never reach Node, up or not.
func TestLoginOwnedG45(t *testing.T) {
	f := &ilink{
		qrs:      []string{`{"ret":0,"qrcode":"tok","qrcode_img_content":"https://liteapp.weixin.qq.com/q/one"}`},
		statuses: []string{`{"status":"wait"}`, `{"status":"confirmed","bot_token":"bt","ilink_bot_id":"b@im.bot","ilink_user_id":"u@im.wechat"}`},
	}
	reg, s, n := setup(t, f)
	bot := &fakeBot{}
	var mu sync.Mutex
	started := 0
	s.Bot = bot
	s.Start = func() {
		mu.Lock()
		started++
		mu.Unlock()
		bot.log("start")
	}
	s.Wake = func(context.Context) error { t.Error("woke Node"); return nil }
	o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200)
	if q, _ := o.Val("qrcode").(string); !strings.HasPrefix(q, "data:image/png;base64,") {
		t.Fatalf("qrcode %.60s", jsonx.MarshalString(o))
	}
	waitFor(t, func() bool { return strings.Contains(bot.list(), "adopt") })
	if bot.list() != "prepare,start,adopt" || n.opList() != "" {
		t.Fatalf("bot %q ops %q", bot.list(), n.opList())
	}
	if o := routetest.Obj(t, reg, "GET", "/api/weixin/qrcode", "", 200); jsonx.MarshalString(o) != `{"qrcode":null,"expired":false,"loggedIn":true}` {
		t.Fatalf("logged in %s", jsonx.MarshalString(o))
	}
	routetest.Obj(t, reg, "POST", "/api/weixin/logout", "", 200)
	if !strings.HasSuffix(bot.list(), ",prepare,logout") || n.opList() != "" {
		t.Fatalf("logout bot %q ops %q", bot.list(), n.opList())
	}
	mu.Lock()
	defer mu.Unlock()
	if started != 1 {
		t.Fatalf("started %d", started)
	}
}
