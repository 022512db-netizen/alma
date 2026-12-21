package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// chIsolateLocal gives the test its own localStorage file
// (native-ui-local.json beside the data dir), empty.
func chIsolateLocal(t *testing.T) {
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	pmLocal.Lock()
	pmLocal.loaded = false
	pmLocal.Unlock()
	t.Cleanup(func() {
		pmLocal.Lock()
		pmLocal.loaded = false
		pmLocal.Unlock()
	})
}

// The Channels page has the sidebar's Show External Chats, so a bot's
// chats (WeChat…) can be put in the chat list from where the bot is set
// up (X: @iamforu_).
func TestChannelsShowInChatList(t *testing.T) {
	chIsolateLocal(t)
	sh := newSettingsHarness(t, "channels", 900)
	pageState[chState](&sh.a.sw, "channels").tab = "weixin"
	sh.frames(20)
	const title = "Show channel chats in the chat list"
	was := sh.a.palExternal()
	sh.clickSwitch(t, title)
	sh.frames(10)
	chShot(sh.tt, "channels-switch-on.png")
	if sh.a.showExternal == was || sh.a.menus.external == was {
		t.Fatalf("the switch left external chats at %v", was)
	}
	if pmLocalBool("alma-show-external-threads") == was {
		t.Fatal("the choice isn't kept")
	}
	sh.clickSwitch(t, title)
	sh.frames(10)
	if sh.a.showExternal != was || pmLocalBool("alma-show-external-threads") != was {
		t.Fatal("the switch doesn't turn back")
	}
}

// With the Channels page's switch on, a WeChat chat (which the server
// lists only with showExternal) joins the main window's chat list at once,
// filed under the project its binding names (X: @iamforu_).
func TestChannelChatJoinsList(t *testing.T) {
	chIsolateLocal(t)
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	now := time.Now().UTC()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/threads":
			list := `[{"id":"t1","title":"Hello","createdAt":"` + now.Format(time.RFC3339) + `","updatedAt":"` + now.Format(time.RFC3339) + `"}`
			if r.URL.Query().Get("showExternal") == "true" {
				list += `,{"id":"wx1","title":"帮我整理一下今天的会议纪要","workspaceId":"ws-tutu","createdAt":"` + now.Format(time.RFC3339) + `","updatedAt":"` + now.Add(time.Minute).Format(time.RFC3339) + `"}`
			}
			_, _ = w.Write([]byte(list + "]"))
		case "/api/workspaces":
			_, _ = w.Write([]byte(`[{"id":"ws-tutu","name":"TutuAi","path":"/Users/me/TutuAi","showInList":true}]`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	ch := make(chan func(), 256)
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	a.post = func(fn func()) { ch <- fn }
	a.connected = true
	tt := ui.NewTester(a.View, 1200, 760)
	tt.SetDark(true)
	settle := func(n int) {
		for range n {
			for drained := false; !drained; {
				select {
				case fn := <-ch:
					fn()
				default:
					drained = true
				}
			}
			time.Sleep(2 * time.Millisecond)
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
		}
	}
	shot := func(name string) { chShot(tt, name) }
	const title = "帮我整理一下今天的会议纪要"
	settle(20)
	if a.palExternal() {
		t.Fatal("external chats start on in a fresh profile")
	}
	if tt.HasText(title) {
		t.Fatal("the WeChat chat is listed with external chats off")
	}
	shot("list-off.png")
	a.palSetExternal(true) // the Channels page's switch
	settle(20)
	if !tt.HasText(title) {
		t.Fatalf("the WeChat chat isn't listed with the switch on: %q", tt.Texts())
	}
	shot("list-on.png")
}

// Show External Chats kept on lists channel chats from the first fetch
// after a start, a reload or a reconnect, without the More menu or the
// Channels page being opened first (Discord: doraemon).
func TestChannelChatListedAfterRestart(t *testing.T) {
	chIsolateLocal(t)
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	pmLocalSet("alma-show-external-threads", true) // kept by an earlier run
	pmLocal.Lock()
	pmLocal.loaded = false // read it back from the file, as a new start does
	pmLocal.Unlock()
	now := time.Now().UTC().Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/threads" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		list := `[{"id":"t1","title":"Hello","createdAt":"` + now + `","updatedAt":"` + now + `"}`
		if r.URL.Query().Get("showExternal") == "true" {
			list += `,{"id":"tg1","title":"Telegram chat","createdAt":"` + now + `","updatedAt":"` + now + `"}`
		}
		_, _ = w.Write([]byte(list + "]"))
	}))
	t.Cleanup(srv.Close)
	ch := make(chan func(), 256)
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	a.post = func(fn func()) { ch <- fn }
	a.connected = true
	a.threadsReady = false
	drain := func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case fn := <-ch:
				fn()
				if a.threadsReady {
					return
				}
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	has := func() bool {
		for _, th := range a.threads {
			if th.ID == "tg1" {
				return true
			}
		}
		return false
	}
	a.fetchThreads()
	drain()
	if !has() {
		t.Fatal("the Telegram chat isn't listed after a start with the switch kept on")
	}
	if !a.showExternal {
		t.Fatal("the switch kept on reads off after a start")
	}
	a.threadsReady = false
	a.refreshAll() // a reconnect
	drain()
	if !has() {
		t.Fatal("a reconnect dropped the Telegram chat")
	}
}
