//go:build e2e

package app

import (
	"bytes"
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
)

// d3FakeLLM streams fakeReply word by word, pausing after `hold` words
// until the gate's channel is closed, so a test can shoot the mid-stream frame.
func d3FakeLLM(t *testing.T, hold int, gate func() chan struct{}) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"object":"list","data":[{"id":"fake-1","object":"model"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"x","object":"chat.completion","created":1,"model":"fake-1","choices":[{"index":0,"message":{"role":"assistant","content":"Say hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		chunk := func(delta string, finish string) {
			d, _ := json.Marshal(delta)
			fin := "null"
			if finish != "" {
				fin = `"` + finish + `"`
			}
			fmt.Fprintf(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"fake-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%s},\"finish_reason\":%s}]}\n\n", d, fin)
			fl.Flush()
		}
		for i, wd := range strings.SplitAfter(fakeReply, " ") {
			if i == hold {
				select {
				case <-gate():
				case <-r.Context().Done():
					return
				}
			}
			chunk(wd, "")
			time.Sleep(15 * time.Millisecond)
		}
		chunk("", "stop")
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return "http://" + ln.Addr().String() + "/v1"
}

// d3QcTester is TestE2EQwQuickChat's Quick Chat child window at 600x400.
func d3QcTester(t *testing.T, base string, ready func(child *App) bool) (*App, *ui.Tester, *pump) {
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	main.Connect(base)
	t.Cleanup(main.Close)
	child := New()
	child.post = p.post
	child.qw.quick = true
	child.qw.parent = main
	child.sidebarShown = false
	main.qw.qc = &qwQc{app: child}
	tt := ui.NewTester(child.qwQcView, 600, 400)
	tt.SetScale(2)
	child.Connect(base)
	t.Cleanup(child.Close)
	p.until(t, "connect", 20*time.Second, tt, func() bool { return child.connected && main.connected && ready(child) })
	return child, tt, p
}

// TestE2ED3QcNoModel: Quick Chat with no provider configured — the
// "No models available" placeholder over a disabled input.
func TestE2ED3QcNoModel(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	child, tt, _ := d3QcTester(t, base, func(c *App) bool { return c.settingsTree != nil })
	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		child.qwQcNewChat()
		tt.Move(1, 300)
		tt.Advance(600 * time.Millisecond)
		shot(t, tt, scheme+"-qc-nomodel")
	}
}

// TestE2ED3QcStreaming: the Quick Chat reply held mid-stream after
// "Hello from **native** Alma. ".
func TestE2ED3QcStreaming(t *testing.T) {
	base := os.Getenv("ALMA_E2E_URL")
	if base == "" {
		t.Skip("ALMA_E2E_URL not set")
	}
	var mu sync.Mutex
	release := make(chan struct{})
	gate := func() chan struct{} { mu.Lock(); defer mu.Unlock(); return release }
	llm := d3FakeLLM(t, 4, gate)
	body, _ := json.Marshal(map[string]any{
		"id": "fake", "name": "Fake", "type": "custom", "apiKey": "x", "baseURL": llm,
		"enabled": true, "models": []string{"fake-1"}, "apiFormat": "openai-chat",
	})
	resp, err := http.Post(base+"/api/providers", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	sreq, _ := http.NewRequest(http.MethodPut, base+"/api/settings", strings.NewReader(`{"chat":{"defaultModel":"fake:fake-1"}}`))
	sreq.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(sreq); err == nil {
		resp.Body.Close()
	}
	child, tt, p := d3QcTester(t, base, func(c *App) bool { return len(c.models) > 0 && c.defaultModel != "" })
	for i, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		child.qwQcNewChat()
		tt.Advance(500 * time.Millisecond)
		child.send("Say hi")
		p.until(t, "thread created", 10*time.Second, tt, func() bool { return child.current != "" })
		id := child.current
		p.until(t, "partial reply", 20*time.Second, tt, func() bool {
			ts := child.states[id]
			if ts == nil || ts.data == nil {
				return false
			}
			for _, m := range ts.data.Messages {
				if m.Role() == "assistant" && strings.Contains(messageText(&m), "native") {
					return true
				}
			}
			return false
		})
		tt.Move(1, 300)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, scheme+"-qc-streaming")
		// Let the reply finish (the dark pass then holds on a fresh gate).
		mu.Lock()
		close(release)
		if i == 0 {
			release = make(chan struct{})
		}
		mu.Unlock()
		p.until(t, "reply done", 30*time.Second, tt, func() bool { return !child.generating[id] })
	}
}
