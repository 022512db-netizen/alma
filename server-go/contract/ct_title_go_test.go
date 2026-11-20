//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(title): a thread's auto title and POST
// /api/threads/:id/regenerate-title (Go's internal/threadshttp/title.go in
// go mode, server.ts generateThreadTitle in node mode): the tool model's
// request, the broadcasts in order, the stored title.

const ctTitleSystem = `You are a helpful assistant that generates concise, descriptive titles for chat conversations.
Generate a short title (3-8 words) that captures the main topic or purpose of the conversation.
The title should be clear and informative, not generic.
IMPORTANT: The title MUST be in the same language as the user's message. If the user writes in Chinese, respond with a Chinese title. If the user writes in Japanese, respond with a Japanese title. If the user writes in English, respond with an English title. And so on for any other language.
Do NOT use quotes around the title.
Do NOT include any explanation, just output the title directly.`

func isTitleReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("generates concise, descriptive titles")) && bytes.Contains(r.Body, []byte(tag))
	}
}

// jsonStrings is every string in a decoded JSON value.
func jsonStrings(v any, out map[string]bool) {
	switch x := v.(type) {
	case string:
		out[x] = true
	case map[string]any:
		for _, e := range x {
			jsonStrings(e, out)
		}
	case []any:
		for _, e := range x {
			jsonStrings(e, out)
		}
	}
}

func titleReqs(llm *mockllm.Server, tag string) []mockllm.Request {
	var out []mockllm.Request
	for _, r := range llm.Requests() {
		if isTitleReq(tag)(&r) {
			out = append(out, r)
		}
	}
	return out
}

// titleEvents is the title_generating / title_generated broadcasts for tid
// after mark, as JSON text of their data.
func titleEvents(ws *ctWS, mark int, tid string) []string {
	var out []string
	for _, m := range ws.since(mark) {
		if (m["type"] == "title_generating" || m["type"] == "title_generated") && dig(m, "data", "id") == tid {
			out = append(out, str(m["type"])+" "+string(mustJSON(m["data"])))
		}
	}
	return out
}

func titleTurn(t *testing.T, c *ctClient, ws *ctWS, model, tid, text string) {
	t.Helper()
	mark := ws.mark()
	ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
		"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "tools": []string{},
		"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": text}}},
	}})
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn did not complete; types %v", evTypes(evs))
	}
}

func TestCtTitle(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	before := c.get("/api/settings").Want(200).Obj()
	chat, _ := before["chat"].(map[string]any)
	patched := map[string]any{}
	for k, v := range chat {
		patched[k] = v
	}
	patched["titleInstructions"] = "  Use Title Case.  "
	ctPatchSettings(t, c, map[string]any{"chat": patched})
	ws := wsDial(t, "/ws/threads")

	t.Run("auto", func(t *testing.T) {
		tag := uniq("ct-title")
		llm.On(isTitleReq(tag), mockllm.Reply{Text: `  "Tagged ` + tag + `"  `})
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": "New Chat"})["id"])
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "say hi "+tag)
		ws.waitFor(mark, 30*time.Second, "title_generated", func(m map[string]any) bool {
			return m["type"] == "title_generated" && dig(m, "data", "id") == tid
		})
		want := "Tagged " + tag
		got := titleEvents(ws, mark, tid)
		exp := []string{
			`title_generating {"id":"` + tid + `","isGeneratingTitle":true}`,
			`title_generated {"id":"` + tid + `","isGeneratingTitle":false,"title":"` + want + `"}`,
		}
		if strings.Join(got, "\n") != strings.Join(exp, "\n") {
			t.Fatalf("title broadcasts\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(exp, "\n"))
		}
		if title := str(c.get("/api/threads/" + esc(tid)).Want(200).Obj()["title"]); title != want {
			t.Fatalf("stored title %q", title)
		}
		reqs := titleReqs(llm, tag)
		if len(reqs) != 1 {
			t.Fatalf("tool model asked %d times", len(reqs))
		}
		r := reqs[0]
		if h := r.Header.Get("X-Session-Id"); h != tid {
			t.Fatalf("x-session-id %q", h)
		}
		strs := map[string]bool{}
		jsonStrings(r.JSON, strs)
		sys := ctTitleSystem + "\n\nThe user's own instructions for titles, which take precedence over the above:\nUse Title Case."
		user := "Generate a concise title for this conversation:\n\nuser: say hi " + tag
		if !strs[sys] || !strs[user] {
			t.Fatalf("title request lacks the instructions or the prompt: %s", r.Body)
		}
	})

	t.Run("fallback", func(t *testing.T) {
		tag := uniq("ct-tfb")
		llm.On(isTitleReq(tag), mockllm.Reply{Status: 400, ErrorMessage: "no titles today"})
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": "New Chat"})["id"])
		text := "  please summarise the quarterly report for " + tag + " and the appendix  "
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, text)
		ev := ws.waitFor(mark, 30*time.Second, "title_generated", func(m map[string]any) bool {
			return m["type"] == "title_generated" && dig(m, "data", "id") == tid
		})
		trimmed := strings.TrimSpace(text)
		want := string([]rune(trimmed)[:48]) + "…"
		if str(dig(ev, "data", "title")) != want || dig(ev, "data", "isGeneratingTitle") != false {
			t.Fatalf("fallback broadcast %s", mustJSON(ev))
		}
		if title := str(c.get("/api/threads/" + esc(tid)).Want(200).Obj()["title"]); title != want {
			t.Fatalf("stored title %q want %q", title, want)
		}
		got := titleEvents(ws, mark, tid)
		if len(got) < 3 || !strings.HasPrefix(got[0], `title_generating {"id":"`+tid+`","isGeneratingTitle":true}`) ||
			got[1] != `title_generating {"id":"`+tid+`","isGeneratingTitle":false}` {
			t.Fatalf("title broadcasts %v", got)
		}
	})

	t.Run("regenerate", func(t *testing.T) {
		tag := uniq("ct-treg")
		llm.Once(isTitleReq(tag), mockllm.Reply{Text: "First " + tag})
		llm.Once(isTitleReq(tag), mockllm.Reply{Text: "「Second " + tag + "」"})
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": "New Chat"})["id"])
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "regen me "+tag)
		ws.waitFor(mark, 30*time.Second, "title_generated", func(m map[string]any) bool {
			return m["type"] == "title_generated" && dig(m, "data", "id") == tid
		})

		mark = ws.mark()
		res := c.post("/api/threads/"+esc(tid)+"/regenerate-title", nil).Want(200).Obj()
		want := "Second " + tag
		if res["title"] != want || len(res) != 1 {
			t.Fatalf("regenerate %v", res)
		}
		// The broadcast comes on the socket, not with the answer: wait for it.
		ws.waitFor(mark, 10*time.Second, "title_generated", func(m map[string]any) bool {
			return m["type"] == "title_generated" && dig(m, "data", "id") == tid
		})
		got := titleEvents(ws, mark, tid)
		exp := []string{
			`title_generating {"id":"` + tid + `","isGeneratingTitle":true}`,
			`title_generated {"id":"` + tid + `","isGeneratingTitle":false,"title":"` + want + `"}`,
		}
		if strings.Join(got, "\n") != strings.Join(exp, "\n") {
			t.Fatalf("regenerate broadcasts\n%s", strings.Join(got, "\n"))
		}
		reqs := titleReqs(llm, tag)
		if len(reqs) != 2 {
			t.Fatalf("tool model asked %d times", len(reqs))
		}
		strs := map[string]bool{}
		jsonStrings(reqs[1].JSON, strs)
		var conv string
		for s := range strs {
			if strings.HasPrefix(s, "Generate a concise title") {
				conv = s
			}
		}
		if !strings.HasPrefix(conv, "Generate a concise title for this conversation:\n\nuser: regen me "+tag+"\n\nassistant: ") {
			t.Fatalf("regenerate prompt %q", conv)
		}

		// Renamed while the tool model thinks: the name someone chose wins.
		mine := "Mine " + tag
		var once sync.Once
		llm.Once(func(r *mockllm.Request) bool {
			if !isTitleReq(tag)(r) {
				return false
			}
			once.Do(func() {
				b, _ := json.Marshal(map[string]any{"title": mine})
				req, _ := http.NewRequest(http.MethodPut, ctBase+"/api/threads/"+esc(tid), bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
				if resp, err := http.DefaultClient.Do(req); err == nil {
					resp.Body.Close()
				}
			})
			return true
		}, mockllm.Reply{Text: "Third " + tag})
		mark = ws.mark()
		res = c.post("/api/threads/"+esc(tid)+"/regenerate-title", nil).Want(200).Obj()
		if res["title"] != mine {
			t.Fatalf("regenerate after a rename %v", res)
		}
		ws.waitFor(mark, 10*time.Second, "title_generating false", func(m map[string]any) bool {
			return m["type"] == "title_generating" && dig(m, "data", "id") == tid && dig(m, "data", "isGeneratingTitle") == false
		})
		got = titleEvents(ws, mark, tid)
		exp = []string{
			`title_generating {"id":"` + tid + `","isGeneratingTitle":true}`,
			`title_generating {"id":"` + tid + `","isGeneratingTitle":false}`,
		}
		if strings.Join(got, "\n") != strings.Join(exp, "\n") {
			t.Fatalf("rename broadcasts\n%s", strings.Join(got, "\n"))
		}
		if title := str(c.get("/api/threads/" + esc(tid)).Want(200).Obj()["title"]); title != mine {
			t.Fatalf("stored title %q", title)
		}

		// Nothing usable came back: 502, and the flag goes down.
		llm.Once(isTitleReq(tag), mockllm.Reply{Text: `""`})
		mark = ws.mark()
		bad := c.post("/api/threads/"+esc(tid)+"/regenerate-title", nil).Want(502).Obj()
		if bad["error"] != "No title came back; check the tool model in Settings" {
			t.Fatalf("502 body %v", bad)
		}
		ws.waitFor(mark, 10*time.Second, "title_generating false", func(m map[string]any) bool {
			return m["type"] == "title_generating" && dig(m, "data", "id") == tid && dig(m, "data", "isGeneratingTitle") == false
		})
		got = titleEvents(ws, mark, tid)
		if strings.Join(got, "\n") != strings.Join(exp, "\n") {
			t.Fatalf("502 broadcasts\n%s", strings.Join(got, "\n"))
		}
	})

	t.Run("regenerate-errors", func(t *testing.T) {
		if r := c.post("/api/threads/ct-no-such-thread/regenerate-title", nil).Want(404).Obj(); r["error"] != "Thread not found" {
			t.Fatalf("404 body %v", r)
		}
		tid := str(ctThread(t, c, nil)["id"])
		if r := c.post("/api/threads/"+esc(tid)+"/regenerate-title", nil).Want(400).Obj(); r["error"] != "The thread has no messages yet" {
			t.Fatalf("400 body %v", r)
		}
	})
}
