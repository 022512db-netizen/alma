package macnotify

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A chat seen under its app can be switched off on its own (Discord: tangcuyu).
func TestSeenChatsAndMutedChats(t *testing.T) {
	var e SeenApp
	for _, n := range []string{"闲聊群", "Boss", "闲聊群", "", "闲聊群"} {
		e.AddChat(n)
	}
	e.AddChat("boss")
	got := jsonx.MarshalString(SeenAppJSON(e).Val("chats"))
	if want := `[{"name":"闲聊群","count":3},{"name":"Boss","count":2}]`; got != want {
		t.Fatalf("chats = %s, want %s", got, want)
	}
	b := Batch{BundleID: "com.tencent.xinWeChat", App: "WeChat", Items: []Notification{
		{RecID: 1, Title: "闲聊群", Body: "张三: hi"},
		{RecID: 2, Title: " Boss ", Body: "call me"},
		{RecID: 3, Title: "闲聊群2", Body: "x"},
	}}
	out := DropMutedChats(b, []string{ChatKey("com.tencent.xinwechat", "闲聊群")})
	if len(out.Items) != 2 || out.Items[0].RecID != 2 || out.Items[1].RecID != 3 {
		t.Fatalf("kept %+v", out.Items)
	}
	if out := DropMutedChats(b, []string{"other.app:闲聊群"}); len(out.Items) != 3 {
		t.Fatal("a chat muted under another app is still let in here")
	}
}
