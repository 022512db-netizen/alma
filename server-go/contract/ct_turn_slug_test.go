//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// Turn begin S1: a first turn on a thread with no workspace provisions a
// session workspace named by the tool model (server.ts
// generateSlugFromUserMessage; Go's internal/threadshttp/slug.go when
// ALMA_GO_SLUG_URL is handed to Node). The golden keeps, per case, the
// tool model's request body, and the folder and name of the workspace the
// thread got (thread_workspace_set / workspace_created).

func isSlugReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("You name folders.")) && bytes.Contains(r.Body, []byte(tag))
	}
}

// slugInGo: turn begin S1 is on (go mode, routes on, no kill switch).
func slugInGo() bool {
	return ctServer() == "go" && os.Getenv("ALMA_GO_ROUTES") != "off" && os.Getenv("ALMA_NODE_GEN_SLUG") != "1" &&
		os.Getenv("ALMA_NODE_GEN_OWNER") != "1" && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

var ctChatID = regexp.MustCompile(`^chat-[0-9a-zA-Z_-]{8}$`)

func TestCtTurnSlug(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ws := wsDial(t, "/ws/threads")
	var lines []string

	cases := []struct {
		name, title, text string
		reply             mockllm.Reply
	}{
		{"answer", "", "  帮我写一个爬虫 TAG  ", mockllm.Reply{Text: `  "Quantum Ünïcode Name!! TAG-"  `}},
		{"quoted-once", "", "name me TAG", mockllm.Reply{Text: `'TAG'"`}},
		{"too-short", "", "short TAG", mockllm.Reply{Text: ` "!" `}},
		{"error", "", "error TAG", mockllm.Reply{Status: 400, ErrorMessage: "no slugs today"}},
		{"title-hint", "Folder From Title TAG", "the message TAG", mockllm.Reply{Text: "from-title-TAG"}},
	}
	for _, tc := range cases {
		tag := uniq("ct-slug")
		norm := func(s string) string { return strings.ReplaceAll(s, tag, "TAG") }
		sub := func(s string) string { return strings.ReplaceAll(s, "TAG", tag) }
		reply := tc.reply
		reply.Text = sub(reply.Text)
		llm.On(isSlugReq(tag), reply)
		title := "New Chat"
		if tc.title != "" {
			title = sub(tc.title)
		}
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": title})["id"])
		from := b25LogLen(t)
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, sub(tc.text))
		set := ws.waitFor(mark, 30*time.Second, "thread_workspace_set", func(m map[string]any) bool {
			return m["type"] == "thread_workspace_set" && dig(m, "data", "id") == tid
		})
		wid := str(dig(set, "data", "workspaceId"))
		var created map[string]any
		for _, m := range ws.since(mark) {
			if m["type"] == "workspace_created" && dig(m, "data", "id") == wid {
				created = m
			}
		}
		if created == nil {
			t.Fatalf("%s: no workspace_created for %s", tc.name, wid)
		}
		if b24HasLog(t) {
			want := 0
			if slugInGo() {
				want = 1
			}
			if k := b27Count(t, from, "[SlugGen] answered in Go"); k != want {
				t.Errorf("%s: %d slug(s) answered in Go, want %d", tc.name, k, want)
			}
		}
		lines = append(lines, "== "+tc.name)
		var reqs []mockllm.Request
		for _, r := range llm.Requests() {
			if isSlugReq(tag)(&r) {
				reqs = append(reqs, r)
			}
		}
		lines = append(lines, "slug requests: "+itoa(len(reqs)))
		for _, r := range reqs {
			b, _ := json.Marshal(r.JSON)
			lines = append(lines, "body: "+norm(string(b)))
			// The turn's chat (llm-session.ts): the thread id.
			sid := r.Header.Get("X-Session-Id")
			if sid == tid {
				sid = "THREAD"
			}
			lines = append(lines, "x-session-id: "+norm(sid))
		}
		folder := filepath.Base(str(dig(set, "data", "workspacePath")))
		if ctChatID.MatchString(folder) {
			folder = "chat-ID"
		}
		lines = append(lines, "folder: "+norm(folder))
		lines = append(lines, "name: "+norm(str(dig(created, "data", "name"))))
		if p := str(dig(created, "data", "path")); p != str(dig(set, "data", "workspacePath")) {
			t.Fatalf("%s: workspace_created path %q", tc.name, p)
		}
	}
	goldenCompare(t, "turn-slug.golden.txt", lines)
}
