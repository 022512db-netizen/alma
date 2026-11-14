//go:build contract

package contract

import (
	"fmt"
	"net/url"
	"regexp"
	"testing"
)

// B80: the relay "Sign in with Google" flow, now Go's — connect-account,
// the team host's sign-in, and the loopback callback's pages byte for byte
// (stale, malformed, reused, a repeated key, both purposes). The callback
// is driven with a fake token; the relay URL is http://127.0.0.1:1, so no
// relay or community site is contacted. The state and the loopback port
// are masked. Node, Go, go-proxy and TURNS share one golden.
func TestCtMobileRelayOAuthB80(t *testing.T) {
	c := newClient(t)
	st := c.get("/api/mobile-relay/status").Want(200).Obj()
	if st["hasToken"] == true || st["enabled"] == true {
		t.Skipf("this server already has Remote Access set up; the test would replace it")
	}
	before, _ := c.get("/api/settings").Want(200).Obj()["mobileRelay"].(map[string]any)
	t.Cleanup(func() {
		c.post("/api/mobile-relay/disable", nil)
		c.post("/api/mobile-relay/token", map[string]any{"relayToken": ""})
		restore := map[string]any{"enabled": false, "serverUrl": "", "connectCode": ""}
		for k, v := range before {
			if k != "registrationKey" {
				restore[k] = v
			}
		}
		c.put("/api/settings", map[string]any{"mobileRelay": restore})
	})
	c.put("/api/settings", map[string]any{"mobileRelay": map[string]any{"enabled": false, "serverUrl": ctRelayURL}}).Want(200)

	stateRe := regexp.MustCompile(`state=[A-Za-z0-9_-]{22}|"state":"[A-Za-z0-9_-]{22}"`)
	portRe := regexp.MustCompile(`redirect_port=\d+`)
	mask := func(s string) string {
		return stateRe.ReplaceAllString(portRe.ReplaceAllString(s, "redirect_port=<port>"), "<state>")
	}
	var lines []string
	step := func(label string, res *ctResp) {
		t.Helper()
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+mask(string(res.Body)))
	}
	status := func(label string) {
		t.Helper()
		s := c.get("/api/mobile-relay/status").Want(200).Obj()
		lines = append(lines, fmt.Sprintf("%s: enabled=%v hasToken=%v email=%v url=%v code=%v",
			label, s["enabled"], s["hasToken"], s["accountEmail"], s["serverUrl"], s["connectUrl"] != nil || s["pairingLink"] != nil))
	}
	begin := func(path string) string {
		t.Helper()
		res := c.post(path, nil)
		step("begin "+path, res)
		return str(res.Want(200).Obj()["state"])
	}
	cb := func(label, query string) {
		t.Helper()
		step("callback "+label, c.get("/api/mobile-relay/oauth-callback"+query))
	}
	tok := ctFakeRelayToken("b80@example.invalid")

	cb("no query", "")
	cb("stale", "?state=ct-b80-none&token="+url.QueryEscape(tok))
	s1 := begin("/api/mobile-relay/connect-account")
	cb("malformed", "?state="+s1+"&token=a.b.c")
	cb("reused", "?state="+s1+"&token="+url.QueryEscape(tok))
	s2 := begin("/api/mobile-relay/connect-account")
	cb("repeated state", "?state="+s2+"&state="+s2+"&token="+url.QueryEscape(tok))
	cb("repeated token", "?state="+s2+"&token="+url.QueryEscape(tok)+"&token="+url.QueryEscape(tok))
	status("after failures")
	s3 := begin("/api/mobile-relay/connect-account")
	cb("signed in", "?token="+url.QueryEscape(tok)+"&state="+s3)
	status("signed in")
	c.post("/api/mobile-relay/disable", nil).Want(200)
	c.post("/api/mobile-relay/token", map[string]any{"relayToken": ""}).Want(200)

	s4 := begin("/api/team/host/relay/sign-in")
	cb("team", "?state="+s4+"&token="+url.QueryEscape(ctFakeRelayToken("team@example.invalid")))
	status("team signed in")
	goldenCompare(t, "mobile_relay_oauth_b80.golden", lines)
}
