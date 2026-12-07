//go:build e2e

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// e2SlowLLM is an OpenAI-compatible fake that streams a long reply slowly,
// so a turn is still running when the test acts, and records what each
// streamed request asked.
type e2SlowLLM struct {
	mu   sync.Mutex
	reqs []string // each streamed request's body
}

func (l *e2SlowLLM) bodies() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.reqs...)
}

func e2StartSlowLLM(t *testing.T) (*e2SlowLLM, string) {
	l := &e2SlowLLM{}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.Unmarshal(buf.Bytes(), &req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Steering"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			return
		}
		l.mu.Lock()
		l.reqs = append(l.reqs, buf.String())
		l.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta, finish string) {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
		}
		for i := 0; i < 60; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
			}
			chunk(fmt.Sprintf("word%d ", i), "")
			time.Sleep(60 * time.Millisecond)
		}
		chunk("", "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return l, "http://" + ln.Addr().String() + "/v1"
}

// e2Seed points the fake provider at llm and makes it the default model.
func e2Seed(t *testing.T, llm string) string {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		req, _ := http.NewRequest(http.MethodPut, base+"/api/providers/fake", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if resp, err = http.DefaultClient.Do(req); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if err := api.NewClient(base).UpdateSettings(context.Background(), map[string]any{"chat": map[string]any{"defaultModel": "fake:fake-1"}}); err != nil {
		t.Fatal(err)
	}
	return base
}

// TestE2EE2QcSteer: in Quick Chat a message sent while the reply streams
// steers the running turn (QuickChat.tsx's one PromptInputSubmit →
// steer_generation): nothing is queued, the server persists it as a
// user-steer-* row marked steering, and the turn goes on.
func TestE2EE2QcSteer(t *testing.T) {
	llm, url := e2StartSlowLLM(t)
	base := e2Seed(t, url)
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	main.Connect(base)
	defer main.Close()
	child := New()
	child.post = p.post
	child.qw.quick = true
	child.qw.parent = main
	child.sidebarShown = false
	main.qw.qc = &qwQc{app: child}
	tt := ui.NewTester(child.qwQcView, 600, 400)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return child.connected && main.connected && len(child.models) > 0 && child.defaultModel != ""
	})
	child.qwQcNewChat()
	tt.Advance(300 * time.Millisecond)
	child.send("Start a long answer")
	p.until(t, "thread created", 10*time.Second, tt, func() bool { return child.current != "" })
	id := child.current
	p.until(t, "streaming", 15*time.Second, tt, func() bool {
		ts := child.states[id]
		return child.generating[id] && ts != nil && ts.data != nil && strings.Contains(e2LastAssistant(ts), "word3")
	})
	const steer = "Steer now please"
	child.draft[id] = steer
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find(i18n.T("chat.stopGeneration", "Stop generation")); !ok {
		t.Error("Quick Chat has no Stop while streaming")
	}
	if err := tt.Click(i18n.T("chat.steer", "Steer")); err != nil {
		t.Fatalf("steer button: %v; texts %q", err, tt.Texts())
	}
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if q := child.cmp.queue[id]; len(q) != 0 {
		t.Fatalf("steer was queued instead: %d", len(q))
	}
	if child.draft[id] != "" {
		t.Errorf("draft not cleared: %q", child.draft[id])
	}
	var steerID string
	p.until(t, "steer row", 10*time.Second, tt, func() bool {
		ts := child.states[id]
		if ts == nil || ts.data == nil {
			return false
		}
		for _, m := range ts.data.Messages {
			if m.Role() == "user" && strings.Contains(m.ID, "user-steer-") && strings.Contains(messageText(&m), steer) {
				steerID = m.ID
				return true
			}
		}
		return false
	})
	if !child.generating[id] {
		t.Error("the turn stopped: a steer must not interrupt it")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(steer) {
		t.Error("the steering message is not shown")
	}
	shot(t, tt, "light-e2-qc-steer")
	for end := time.Now().Add(30 * time.Second); child.generating[id]; {
		if time.Now().After(end) {
			var ids []string
			for _, m := range child.states[id].data.Messages {
				ids = append(ids, m.ID+"/"+m.Role())
			}
			t.Fatalf("turn never ended: child %v main %v rows %v", child.generating, main.generating, ids)
		}
		select {
		case fn := <-p.ch:
			fn()
		case <-time.After(8 * time.Millisecond):
			tt.Frame()
		}
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
	// Exactly one steer row (no optimistic duplicate left behind).
	n := 0
	for _, m := range child.states[id].data.Messages {
		if strings.Contains(messageText(&m), steer) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("steer rows after the turn: %d (want 1, %s)", n, steerID)
	}
	seen := false
	for _, b := range llm.bodies() {
		seen = seen || strings.Contains(b, steer)
	}
	t.Logf("LLM saw the steer: %v (%d streamed requests)", seen, len(llm.bodies()))
}

// TestE2EE2QcStop: Quick Chat's Stop ends the running turn with an empty
// composer (its stop square was a dead steer button — Discord: foam).
func TestE2EE2QcStop(t *testing.T) {
	_, url := e2StartSlowLLM(t)
	base := e2Seed(t, url)
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	main.Connect(base)
	defer main.Close()
	child := New()
	child.post = p.post
	child.qw.quick = true
	child.qw.parent = main
	child.sidebarShown = false
	main.qw.qc = &qwQc{app: child}
	tt := ui.NewTester(child.qwQcView, 600, 400)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return child.connected && main.connected && len(child.models) > 0 && child.defaultModel != ""
	})
	child.qwQcNewChat()
	tt.Advance(300 * time.Millisecond)
	child.send("Start a long answer")
	p.until(t, "thread created", 10*time.Second, tt, func() bool { return child.current != "" })
	id := child.current
	p.until(t, "streaming", 15*time.Second, tt, func() bool {
		ts := child.states[id]
		return child.generating[id] && ts != nil && ts.data != nil && strings.Contains(e2LastAssistant(ts), "word3")
	})
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find(i18n.T("chat.steer", "Steer")); ok {
		t.Error("Steer shown with an empty composer")
	}
	shot(t, tt, "light-e2-qc-stop")
	if err := tt.Click(i18n.T("chat.stopGeneration", "Stop generation")); err != nil {
		t.Fatalf("stop button: %v; texts %q", err, tt.Texts())
	}
	p.until(t, "stopped", 10*time.Second, tt, func() bool { return !child.generating[id] })
	if ts := child.states[id]; strings.Contains(e2LastAssistant(ts), "word59") {
		t.Errorf("the reply ran on to the end: %q", e2LastAssistant(ts))
	}
}

func e2LastAssistant(ts *threadState) string {
	for i := len(ts.data.Messages) - 1; i >= 0; i-- {
		if m := ts.data.Messages[i]; m.Role() == "assistant" {
			return messageText(&m)
		}
	}
	return ""
}

// TestE2EE2TeamEscCentre: the Team header's search input blurs and clears
// on Esc (TeamPage's onKeyDown Escape: clear the text, blur), and a
// jump to a message (a search hit, a reply's quote) centres its row in
// the list (scrollIntoView block 'center') and flashes it.
func TestE2EE2TeamEscCentre(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	req := func(method, path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		if body == nil {
			b = nil
		}
		r, err := http.NewRequest(method, base+path, bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return out
	}
	req("PUT", "/api/settings", map[string]any{"onboarding": map[string]any{"dismissed": true, "permissionsDismissed": true}})
	req("POST", "/api/team/host/enable", map[string]any{"port": 23855, "name": "Acme", "email": "", "relay": false})
	for i := 0; i < 40; i++ {
		s := req("GET", "/api/team/status", nil)
		if h, _ := s["host"].(map[string]any); s["mode"] == "host" && h != nil && h["running"] == true {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	chs := req("GET", "/api/team/channels", nil)
	list, _ := chs["channels"].([]any)
	if len(list) == 0 {
		t.Fatalf("no channels: %v", chs)
	}
	general, _ := list[0].(map[string]any)["threadId"].(string)
	for i := 0; i < 40; i++ {
		req("POST", "/api/team/channels/"+general+"/submit", map[string]any{"text": fmt.Sprintf("Post number %02d", i), "askTeamAlma": false})
	}

	p := &pump{ch: make(chan func(), 4096)}
	a := New()
	a.post = p.post
	tt := ui.NewTester(a.View, 1280, 820)
	tt.SetScale(2)
	a.Connect(base)
	defer a.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool { return a.connected && a.threadsReady })
	settle := func(d time.Duration) {
		for end := tt.Now().Add(d); tt.Now().Before(end); {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
			time.Sleep(time.Millisecond)
		}
	}
	a.sidebarShown = true
	a.navigate("/team")
	p.until(t, "team view", 10*time.Second, tt, func() bool {
		st := a.cvTeam()
		return st.status != nil && st.status.Mode == "host" && len(st.channels) > 0 && len(st.msgs) >= 40 && !st.loading
	})
	settle(1500 * time.Millisecond)
	st := a.cvTeam()

	// Esc in the search input clears and blurs it.
	if err := tt.Click("Search messages"); err != nil {
		t.Fatalf("search input: %v", err)
	}
	settle(100 * time.Millisecond)
	if a.c2().teamFocus != 1 {
		t.Errorf("search input not focused: %d", a.c2().teamFocus)
	}
	tt.Type("Post")
	settle(100 * time.Millisecond)
	if st.searchText != "Post" {
		t.Errorf("search text %q", st.searchText)
	}
	tt.Key(0, ui.KeyEscape)
	settle(200 * time.Millisecond)
	if st.searchText != "" || st.searchOn {
		t.Errorf("Esc left the search: %q on=%v", st.searchText, st.searchOn)
	}
	if a.c2().teamFocus != 0 {
		t.Errorf("Esc did not blur: %d", a.c2().teamFocus)
	}
	if active, _ := tt.TextInputActive(); active {
		t.Error("a text input is still active after Esc")
	}

	// A jump to a middle post centres it.
	target := "Post number 20"
	var slot string
	for i := range st.msgs {
		if len(st.msgs[i].Parts) > 0 && strings.Contains(st.msgs[i].Parts[0].Text, target) {
			slot = st.msgs[i].Slot()
		}
	}
	if slot == "" {
		t.Fatal("no post 20")
	}
	before, _ := tt.Find("Post number 39")
	st.highlight = slot
	settle(1200 * time.Millisecond)
	r, ok := tt.Find(target)
	if !ok {
		t.Fatal("post 20 not shown after the jump")
	}
	if st.flash != slot && st.flashGen == 0 {
		t.Error("the jumped-to row did not flash")
	}
	// The list sits between the header and the composer; its middle is
	// the row's.
	top, _ := tt.Find("Search messages")
	compY := float32(820)
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Message ") {
			if r, ok := tt.Find(s); ok {
				compY = r.Y
			}
		}
	}
	mid := (top.Y + top.H + compY) / 2
	cy := r.Y + r.H/2
	t.Logf("row centre %.1f, list middle ≈ %.1f (latest post was at %.1f; scroll %.1f/%.1f)", cy, mid, before.Y, st.scroll.Y, st.scroll.MaxY)
	if d := cy - mid; d < -40 || d > 40 {
		t.Errorf("jumped row not centred: %.1f vs %.1f", cy, mid)
	}
	shot(t, tt, "light-e2-team-centre")
}

// TestE2EE2Mermaid shoots the flowcharts of mzElkCases (mz_mermaid_elk.go)
// to set beside Electron's.
func TestE2EE2Mermaid(t *testing.T) {
	var threads []any
	for _, k := range mzElkCases {
		threads = append(threads, polThread("e2-mer-"+k[0], "Mermaid "+k[0], [][2]string{{"Draw " + k[0] + ".", "```mermaid\n" + k[1] + "\n```"}}))
	}
	b, _ := json.Marshal(map[string]any{"threads": threads})
	a, p, tt, _ := msgE2EStart(t, string(b))
	defer a.Close()
	polScheme(a, tt, "light")
	for _, k := range mzElkCases {
		polOpen(t, a, p, tt, "e2-mer-"+k[0], 2)
		shot(t, tt, "light-e2-mer-"+k[0])
	}
}
