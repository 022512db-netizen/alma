//go:build e2e

package app

// Alma Chat on another real computer: ALMA_RC_LINK is that computer's
// pairing link (Settings → Remote Access, E2E; or ALMA_RC_LINK_FILE, a
// file holding it), ALMA_RC_WS a folder there
// holding notes.txt and img/dot.png, ALMA_RC_LLM_HOST the name it reaches
// this computer by (for the fake model this test serves). The chat runs on
// that computer's server, through the relay and the E2E tunnel.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// rcE2ELLM is fakeLLM on every interface (the other computer calls it);
// a prompt with "long story" streams for a minute, for Stop.
func rcE2ELLM(t *testing.T, host string) string {
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Content any `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Remote hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			return
		}
		last, _ := json.Marshal(req.Messages[len(req.Messages)-1].Content)
		long := strings.Contains(string(last), "long story")
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta, finish string) bool {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			_, err := fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
			return err == nil && r.Context().Err() == nil
		}
		if long {
			for i := 0; i < 600; i++ {
				if !chunk(fmt.Sprintf("word%d ", i), "") {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
		} else {
			for _, wd := range strings.SplitAfter(fakeReply, " ") {
				chunk(wd, "")
				time.Sleep(15 * time.Millisecond)
			}
		}
		chunk("", "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return fmt.Sprintf("http://%s:%d/v1", host, ln.Addr().(*net.TCPAddr).Port)
}

func TestE2ERcRemoteChat(t *testing.T) {
	base, link, ws := os.Getenv("ALMA_E2E_URL"), os.Getenv("ALMA_RC_LINK"), os.Getenv("ALMA_RC_WS")
	if f := os.Getenv("ALMA_RC_LINK_FILE"); link == "" && f != "" {
		b, _ := os.ReadFile(f)
		link = strings.TrimSpace(string(b))
	}
	if base == "" || link == "" || ws == "" {
		t.Skip("ALMA_E2E_URL / ALMA_RC_LINK / ALMA_RC_WS not set")
	}
	llmHost := os.Getenv("ALMA_RC_LLM_HOST")
	if llmHost == "" {
		llmHost, _ = os.Hostname()
	}
	ctx := context.Background()
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "ui-prefs.json"))
	local := api.NewClient(base)
	if err := local.UpdateSettings(ctx, map[string]any{
		"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true},
	}); err != nil {
		t.Fatal(err)
	}
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hoE2ESealer{}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.hdsConnect(hdsFakeHerdr(t))
	a.Connect(base)
	t.Cleanup(a.Close)
	e := &artE2E{a: a, tt: tt, p: p, base: base}
	e.settle(t, "connect", func() bool { return a.connected && a.threadsReady && a.hds.reg != nil })
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatalf("click %q: %v (on screen: %v)", s, err, tt.Texts())
		}
	}
	clickLast := func(s string) {
		t.Helper()
		fs := tt.FindAll(s)
		if len(fs) == 0 {
			t.Fatalf("no %q on screen: %v", s, tt.Texts())
		}
		f := fs[len(fs)-1]
		tt.ClickAt(f.X+f.W/2, f.Y+f.H/2)
	}
	e.idle(600 * time.Millisecond)
	if tt.HasText("Windows PC") {
		t.Fatal("a computer is listed before any was added")
	}

	// 1. Add the computer (Herdr side's Add computer…, the real pairing).
	click("Herdr")
	e.idle(500 * time.Millisecond)
	click(hdsHostName(nil))
	e.idle(500 * time.Millisecond)
	click("Add computer…")
	e.idle(600 * time.Millisecond)
	a.hds.hdm.addLink, a.hds.hdm.addName = link, "Windows PC"
	e.idle(100 * time.Millisecond)
	click("Add")
	e.wait(t, "added", func() bool { return !a.hds.hdm.adding || (a.hds.hdm.addErr != "" && !a.hds.hdm.addBusy) })
	if a.hds.hdm.addErr != "" {
		shot(t, tt, "rc-0-add-error")
		t.Fatalf("add: %s", a.hds.hdm.addErr)
	}
	hosts := s.list()
	if len(hosts) != 1 {
		t.Fatalf("saved hosts %+v", hosts)
	}
	id := hosts[0].ID
	e.wait(t, "tunnel ready", func() bool {
		st, _ := hdmRemote().Status(id)
		return st.State == herdr.TunnelReady
	})
	st, _ := hdmRemote().Status(id)
	t.Logf("tunnel: %+v", st)

	// 2. Back on Alma: the computer chip, its menu, the pick.
	e.idle(800 * time.Millisecond) // the add dialog fades out
	clickLast("Alma")
	e.idle(800 * time.Millisecond)
	shot(t, tt, "rc-1-chip")
	click(hdsHostName(nil))
	e.idle(500 * time.Millisecond)
	if !a.rc.menu {
		t.Fatal("the computer menu did not open")
	}
	shot(t, tt, "rc-2-menu")
	clickLast("Windows PC")
	// The first pick shows that computer's chat only once it has its
	// threads: never an empty chat in between.
	for deadline := time.Now().Add(20 * time.Second); a.rc.sel != id; {
		if time.Now().After(deadline) {
			t.Fatal("the picked computer's chat never showed")
		}
		if f := a.rcFront(); f != a {
			t.Fatal("switched to another chat than the one picked")
		}
		e.idle(16 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
	}
	if k := a.rcFront(); !k.rcReady() || len(k.threads) == 0 {
		shot(t, tt, "rc-2b-empty")
		t.Fatalf("the remote chat showed before it loaded: connected=%v threadsReady=%v threads=%d", k.connected, k.threadsReady, len(k.threads))
	}
	tt.Frame()
	shot(t, tt, "rc-2b-switched")
	if a.rc.sel != id {
		t.Fatalf("picked %q, want %q", a.rc.sel, id)
	}
	k := a.rcFront()
	if k == a || k.client == nil || !k.client.Remote {
		t.Fatal("the front chat is not the remote computer's")
	}
	e.wait(t, "remote chat connected", func() bool { return k.connected && k.threadsReady })

	// The model lives on that computer: give it the fake provider there.
	llm := rcE2ELLM(t, llmHost)
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	for _, m := range []string{http.MethodPost, http.MethodPut} {
		u := k.client.Base + "/api/providers"
		if m == http.MethodPut {
			u += "/fake"
		}
		req, _ := http.NewRequest(m, u, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := k.client.HTTP.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode < 300 {
			break
		}
		if m == http.MethodPut {
			t.Fatalf("provider on the remote: %d", res.StatusCode)
		}
	}
	if err := k.client.UpdateSettings(ctx, map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	k.loadModels(k.client)
	k.rcLoadChatSettings(k.client)
	e.wait(t, "remote models", func() bool { return len(k.models) > 0 && k.defaultModel == "fake:fake-1" })

	// 3. A message there: created, streamed and stored on that computer.
	k.send("Say hi")
	e.wait(t, "remote thread", func() bool { return k.current != "" })
	tid := k.current
	streamed := false
	e.wait(t, "remote reply", func() bool {
		ts := k.states[tid]
		if ts == nil || ts.data == nil {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "native") && k.generating[tid] && !streamed {
				streamed = true
				shot(t, tt, "rc-3-streaming")
			}
		}
		if k.generating[tid] {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "assistant" && strings.Contains(messageText(&m), "fmt.Println") {
				return true
			}
		}
		return false
	})
	t.Logf("streamed live: %v", streamed)
	tt.Advance(3 * time.Second)
	e.idle(500 * time.Millisecond)
	shot(t, tt, "rc-4-reply")
	snap, err := k.client.Thread(ctx, tid)
	if err != nil || len(snap.Messages) != 2 {
		t.Fatalf("remote server's thread: %v %+v", err, snap)
	}
	if _, err := local.Thread(ctx, tid); err == nil {
		t.Fatal("the remote thread is on this computer's server")
	}

	// 4. Stop: a long reply, stopped mid-stream, stays stopped and partial.
	k.send("Tell me a long story")
	e.wait(t, "long reply streaming", func() bool {
		ts := k.states[tid]
		if ts == nil || ts.data == nil || !k.generating[tid] {
			return false
		}
		last := ts.data.Messages[len(ts.data.Messages)-1]
		return last.Role() == "assistant" && strings.Contains(messageText(&last), "word5 ")
	})
	k.stop(tid)
	e.wait(t, "stopped", func() bool { return !k.generating[tid] })
	e.idle(2 * time.Second)
	snap, _ = k.client.Thread(ctx, tid)
	last := snap.Messages[len(snap.Messages)-1]
	if txt := messageText(&last); last.Role() != "assistant" || strings.Contains(txt, "word500") {
		t.Fatalf("after Stop the reply is %q", txt)
	}
	t.Logf("stopped after %d chars", len(messageText(&last)))

	// 5. Files there: a relative image in the workspace, a file by its path.
	png, err := msgFetchImage(ctx, k.client, "img/dot.png", ws)
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("remote image: %v (%d bytes)", err, len(png))
	}
	notes := rcJoin(ws, "notes.txt")
	b, err := k.rcReadFile(ctx, notes)
	if err != nil || !strings.Contains(string(b), "remote notes") {
		t.Fatalf("remote file %s: %q %v", notes, b, err)
	}
	cp, err := k.rcLocalCopy(notes)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(cp); !strings.Contains(string(got), "remote notes") {
		t.Fatalf("local copy %q", got)
	}

	// 6. This computer's file, attached there: uploaded, readable there.
	k.cmpInit()
	src := filepath.Join(t.TempDir(), "from-mac.txt")
	_ = os.WriteFile(src, []byte("sent from this computer"), 0o600)
	k.rcAttachFile("rc", src, "from-mac.txt", "text/plain", 23)
	e.wait(t, "uploaded", func() bool {
		l := k.cmp.atts["rc"]
		return len(l) == 1 && !l[0].uploading && l[0].filePath != ""
	})
	up := k.cmp.atts["rc"][0].filePath
	t.Logf("uploaded to %s", up)
	if b, err := k.rcReadFile(ctx, up); err != nil || string(b) != "sent from this computer" {
		t.Fatalf("uploaded file reads %q %v", b, err)
	}

	// 6b. An image attached there: uploaded to that computer, and the
	// http://localhost:<its port>/api/gallery/cache/… it answers shows here.
	k.cmpAddImage("img", "dot.png", png, "image/png", int64(len(png)))
	e.wait(t, "image uploaded", func() bool {
		l := k.cmp.atts["img"]
		return len(l) == 1 && l[0].dataURL != ""
	})
	iu := k.cmp.atts["img"][0].dataURL
	t.Logf("image uploaded as %s", iu)
	if jb, err := msgFetchImage(ctx, k.client, iu, ""); err != nil || !bytes.HasPrefix(jb, []byte("\xff\xd8")) {
		t.Fatalf("uploaded image %s does not show here: %v (%d bytes)", iu, err, len(jb))
	}

	// 7. Folders there: the in-app browser lists that computer's disk.
	picked := ""
	k.rcPickDir(func(d string) { picked = d }, nil)
	k.rcBrowseTo(ws)
	e.wait(t, "browse listing", func() bool { return !k.rcb.busy && k.rcb.at.Path != "" })
	names := []string{}
	for _, en := range k.rcb.at.Entries {
		names = append(names, en.Name)
	}
	if strings.Join(names, ",") != "img" {
		t.Fatalf("browse %s: %v (err %q)", k.rcb.at.Path, names, k.rcb.err)
	}
	e.idle(600 * time.Millisecond)
	shot(t, tt, "rc-5-browse")
	click("Choose")
	e.wait(t, "picked", func() bool { return picked != "" })
	if picked != k.rcb.at.Path {
		t.Fatalf("picked %q", picked)
	}
	e.idle(800 * time.Millisecond)
	tt.Frame() // a fresh frame for what follows
	if k.rcb.open || tt.HasText("Choose a folder") {
		r, _ := tt.Find("Choose a folder")
		t.Fatalf("the folder browser stayed open after Choose (open=%v pres=%+v at %+v, pending=%v)", k.rcb.open, k.rcb.pres, r, tt.FramePending())
	}

	// 8. Back to this computer: its own chat, without the remote thread.
	clickLast("Windows PC")
	e.idle(500 * time.Millisecond)
	tt.Frame()
	if !a.rc.menu {
		t.Fatalf("the computer menu did not open: %v", tt.Texts())
	}
	clickLast(hdsHostName(nil))
	e.idle(500 * time.Millisecond)
	if a.rcFront() != a || a.rc.sel != "" {
		t.Fatalf("still on %q", a.rc.sel)
	}
	if a.threadByID(tid) != nil {
		t.Fatal("the remote thread is listed on this computer")
	}
	shot(t, tt, "rc-6-back")
}
