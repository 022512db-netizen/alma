package app

import (
	"encoding/json"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
)

// chJSMerge is the server's deepMerge (electron/server.ts updateSettings,
// server-go/internal/settings deepMerge): an object meets an object key by
// key, anything else replaces.
func chJSMerge(target, source map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range target {
		out[k] = v
	}
	for k, v := range source {
		sm, sok := v.(map[string]any)
		tm, tok := target[k].(map[string]any)
		if sok && tok && sm != nil && tm != nil {
			out[k] = chJSMerge(tm, sm)
		} else {
			out[k] = v
		}
	}
	return out
}

// A channel's workspace binding stays deleted: the trash button's save
// leaves no workspace for the chat on a server that deep-merges settings,
// so the row does not come back when Settings reads them again
// (X: @iamforu_).
func TestChannelBindingDeleteStays(t *testing.T) {
	const chat = "o9cq801G_0LroEvqy0sqbt1fJ-IY@im.wechat"
	var mu sync.Mutex
	store := map[string]any{"weixin": map[string]any{
		"enabled":             true,
		"channelWorkspaceMap": map[string]any{chat: "ws-tutu", "other@im.wechat": "ws-tutu"},
	}}
	var sh *settingsHarness
	sh = newSettingsHarnessWith(t, "channels", 1600, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/api/settings" && r.Method == http.MethodPut:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			store = chJSMerge(store, body)
			b, _ := json.Marshal(store)
			mu.Unlock()
			_, _ = w.Write(b)
			sh.mu.Lock()
			sh.puts = append(sh.puts, body)
			sh.mu.Unlock()
			return true
		case r.URL.Path == "/api/channels/weixin":
			_, _ = w.Write([]byte(`{"channels":[{"externalChatId":"` + chat + `","label":"hello"}]}`))
			return true
		case r.URL.Path == "/api/workspaces":
			_, _ = w.Write([]byte(`[{"id":"ws-tutu","name":"TutuAi"}]`))
			return true
		}
		return false
	})
	pageState[chState](&sh.a.sw, "channels").tab = "weixin"
	mu.Lock()
	sh.a.sw.seed("weixin", deepCopy(store["weixin"]))
	mu.Unlock()
	sh.frames(30)

	rows := sh.tt.FindAll("Remove binding")
	if len(rows) != 2 {
		t.Fatalf("%d binding rows, want 2: %q", len(rows), sh.tt.Texts())
	}
	if !sh.tt.HasText("hello (" + chat + ")") {
		t.Fatalf("the chat's row isn't shown: %q", sh.tt.Texts())
	}
	chShot(sh.tt, "binding-before.png")
	// "hello (o9cq…)" sorts before "other@…": the first row is the chat's.
	r := rows[0]
	sh.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	sh.waitPut(t, 1)
	sh.frames(10)

	mu.Lock()
	saved, _ := store["weixin"].(map[string]any)["channelWorkspaceMap"].(map[string]any)
	stored := deepCopy(store["weixin"])
	mu.Unlock()
	if ws, _ := saved[chat].(string); ws != "" {
		t.Fatalf("the server still binds the chat to %q: %v", ws, saved)
	}
	if saved["other@im.wechat"] != "ws-tutu" {
		t.Fatalf("the other binding went with it: %v", saved)
	}
	if n := len(sh.tt.FindAll("Remove binding")); n != 1 {
		t.Fatalf("%d binding rows after the delete, want 1: %q", n, sh.tt.Texts())
	}

	chShot(sh.tt, "binding-after.png")

	// Settings read again from the server: the row stays gone.
	sh.a.sw.seed("weixin", stored)
	sh.frames(10)
	if sh.tt.HasText("hello (" + chat + ")") {
		t.Fatalf("the deleted binding came back: %q", sh.tt.Texts())
	}
	if n := len(sh.tt.FindAll("Remove binding")); n != 1 {
		t.Fatalf("%d binding rows after a reload, want 1", n)
	}
}

func TestChBindingsMap(t *testing.T) {
	got := chBindingsMap(map[string]string{"a": "w1"}, "b")
	want := map[string]any{"a": "w1", "b": nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("chBindingsMap = %v, want %v", got, want)
	}
	if got := chBindingsMap(map[string]string{"a": "w1"}, ""); !reflect.DeepEqual(got, map[string]any{"a": "w1"}) {
		t.Fatalf("an add wrote %v", got)
	}
}

// chShot saves the tester's frame as name under ALMA_WXCHAN_SHOTS.
func chShot(tt *ui.Tester, name string) {
	if dir := os.Getenv("ALMA_WXCHAN_SHOTS"); dir != "" {
		if f, err := os.Create(filepath.Join(dir, name)); err == nil {
			_ = png.Encode(f, tt.Image())
			f.Close()
		}
	}
}
