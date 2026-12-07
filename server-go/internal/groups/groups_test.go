package groups

import (
	"context"
	"net/http"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestChecks(t *testing.T) {
	reg := router.New("")
	Register(reg, nil)
	for _, c := range []struct{ path, body, msg string }{
		{"/api/groups/0/pin", `{"messageId":1}`, "chatId and messageId required"},
		{"/api/groups/12/pin", `{"messageId":0}`, "chatId and messageId required"},
		{"/api/groups/12/pin", "", "chatId and messageId required"},
		{"/api/groups/abc/unpin", `{}`, "chatId required"},
		{"/api/groups/abc/send", `{"message":"hi"}`, "Invalid chatId"},
		{"/api/groups/-100/send", `{"message":""}`, "Message required"},
		{"/api/groups/-100/send-photo", `{}`, "filePath required"},
		{"/api/groups/0x10/send-document", `{"filePath":null}`, "filePath required"},
		{"/api/groups/%20/send-video", `{"filePath":"/a"}`, "Invalid chatId"},
		{"/api/groups/NaN/leave", "", "Invalid chatId"},
	} {
		o := routetest.Obj(t, reg, http.MethodPost, c.path, c.body, 400)
		if o.Val("error") != c.msg {
			t.Errorf("%s %s: %v, want %s", c.path, c.body, o.Val("error"), c.msg)
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/groups/12/pin", `{"messageId":5}`},
		{"/api/groups/12/unpin", ""},
		{"/api/groups/-100/send", `{"message":"hi"}`},
		{"/api/groups/-100/send-photo", `{"filePath":"/a.png"}`},
		{"/api/groups/1e3/leave", ""},
		{"/api/groups/0/pin", `[1]`},
		{"/api/groups/0/send", `{"message":"\ud800"}`},
	} {
		if _, err := routetest.Do(t, reg, http.MethodPost, c.path, c.body); err != httpx.ErrDefer {
			t.Errorf("%s %s: %v, want defer", c.path, c.body, err)
		}
	}
}

// G40: a request that passed the checks goes to the bot hook first.
func TestBotHook(t *testing.T) {
	reg := router.New("")
	var got []string
	Register(reg, func(_ context.Context, route string, chatID float64, body *jsonx.Object) (int, *jsonx.Object, bool) {
		got = append(got, route)
		if route == "leave" {
			return 0, nil, false
		}
		o := jsonx.NewObject()
		o.Set("chat", chatID)
		o.Set("caption", body.Val("caption"))
		return 200, o, true
	})
	o := routetest.Obj(t, reg, http.MethodPost, "/api/groups/-100/send-photo", `{"filePath":"/a.png","caption":"c"}`, 200)
	if o.Val("chat") != float64(-100) || o.Val("caption") != "c" {
		t.Fatalf("answer %v", jsonx.MarshalString(o))
	}
	if _, err := routetest.Do(t, reg, http.MethodPost, "/api/groups/-100/leave", ""); err != httpx.ErrDefer {
		t.Fatalf("leave: %v, want defer", err)
	}
	routetest.Obj(t, reg, http.MethodPost, "/api/groups/-100/send", `{"message":""}`, 400)
	if len(got) != 2 || got[0] != "send-photo" || got[1] != "leave" {
		t.Fatalf("hook calls %v", got)
	}
}
