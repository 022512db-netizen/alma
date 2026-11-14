//go:build contract

package contract

import (
	"net/url"
	"strings"
	"testing"
)

// B83: GET /api/herdr/chat and /api/herdr/subagent read the session file in
// Go; Node only names the pane's file. The sandbox's hub knows no pane, so
// what is compared here is the lookup's answer for every query shape the
// routes read (the transcripts themselves are compared byte for byte by
// server-go/internal/herdrtranscript's TestGolden). Node, Go, go-proxy and
// TURNS share one golden.
func TestCtHerdrChatB83(t *testing.T) {
	c := newClient(t)
	pane := uniq("ct-b83-pane")
	mask := strings.NewReplacer(pane, "<pane>")
	var lines []string
	step := func(label, path string) {
		t.Helper()
		res := c.get(path)
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+mask.Replace(string(res.Body)))
	}
	p := url.QueryEscape(pane)
	// route: GET /api/herdr/chat
	// route: GET /api/herdr/subagent
	step("chat", "/api/herdr/chat?pane="+p)
	step("chat no pane", "/api/herdr/chat")
	step("chat empty pane", "/api/herdr/chat?pane=")
	step("chat before", "/api/herdr/chat?pane="+p+"&before=100&limit=5")
	step("chat since", "/api/herdr/chat?pane="+p+"&since=0")
	step("chat odd numbers", "/api/herdr/chat?pane="+p+"&before=x&since=-3&limit=9999")
	step("chat repeated pane", "/api/herdr/chat?pane="+p+"&pane=other")
	step("chat bracketed key", "/api/herdr/chat?pane="+p+"&x[y]=1")
	step("chat unicode pane", "/api/herdr/chat?pane="+url.QueryEscape("面板-"+pane))
	step("subagent", "/api/herdr/subagent?pane="+p+"&tool=toolu_01")
	step("subagent no tool", "/api/herdr/subagent?pane="+p)
	step("subagent no pane", "/api/herdr/subagent?tool=x&before=10&limit=1")
	goldenCompare(t, "herdr_chat_b83.golden", lines)
}
