//go:build contract

package contract

import (
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// B74: MCP OAuth sign-in end to end, recorded once in node mode and shared
// by every mode, against a local resource + authorization server: what the
// flow asks of that server (discovery, registration, the token grants and
// their client authentication), the authorization URL, the callback page,
// the refresh a second sign-in makes, a denied sign-in, the callback's
// errors and a server without dynamic client registration. Ports, the
// state, the PKCE values and the token expiry are replaced by names.
func TestCtMCPOAuthB74(t *testing.T) {
	c := newClient(t)
	var (
		mu   sync.Mutex
		reqs []string
		base string
	)
	hdrs := []string{"Content-Type", "Accept", "Mcp-Protocol-Version", "Authorization"}
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		line := "  as " + r.Method + " " + r.URL.RequestURI()
		for _, h := range hdrs {
			if v := r.Header.Get(h); v != "" {
				line += " [" + h + ": " + v + "]"
			}
		}
		if len(b) > 0 {
			line += " " + string(b)
		}
		mu.Lock()
		reqs = append(reqs, line)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		send := func(status int, body string) {
			w.WriteHeader(status)
			io.WriteString(w, body)
		}
		form, _ := url.ParseQuery(string(b))
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource/mcp":
			send(200, `{"resource":"`+base+`/mcp","authorization_servers":["`+base+`/as"],"scopes_supported":["read","offline_access"]}`)
		case "/.well-known/oauth-authorization-server/as":
			send(200, `{"issuer":"`+base+`/as","authorization_endpoint":"`+base+`/as/authorize?tenant=t1","token_endpoint":"`+base+`/as/token",`+
				`"registration_endpoint":"`+base+`/as/register","response_types_supported":["code"],"code_challenge_methods_supported":["S256"],`+
				`"token_endpoint_auth_methods_supported":["client_secret_post"]}`)
		case "/.well-known/oauth-authorization-server":
			// The origin's own server, found for /nodcr: no registration.
			send(200, `{"issuer":"`+base+`","authorization_endpoint":"`+base+`/authorize","token_endpoint":"`+base+`/token","response_types_supported":["code"]}`)
		case "/as/register":
			send(201, `{"client_id":"ct-b74-client","client_secret":"ct-b74-secret","client_id_issued_at":1700000000,"redirect_uris":["http://127.0.0.1/cb"]}`)
		case "/as/token":
			switch form.Get("grant_type") {
			case "authorization_code":
				if form.Get("code") == "bad-code" {
					send(400, `{"error":"invalid_request","error_description":"code rejected"}`)
					return
				}
				send(200, `{"access_token":"at-1","token_type":"bearer","expires_in":3600,"refresh_token":"rt-1","scope":"read"}`)
			case "refresh_token":
				send(200, `{"access_token":"at-2","token_type":"Bearer","expires_in":"7200"}`)
			default:
				send(400, `{"error":"unsupported_grant_type"}`)
			}
		default:
			send(404, `{"error":"not_found"}`)
		}
	}))
	t.Cleanup(as.Close)
	base = as.URL

	stateRE := regexp.MustCompile(`state=[A-Za-z0-9_-]{43}`)
	challengeRE := regexp.MustCompile(`code_challenge=[A-Za-z0-9_-]{43}`)
	verifierRE := regexp.MustCompile(`code_verifier=[^&]+`)
	portRE := regexp.MustCompile(`127\.0\.0\.1(:|%3A)\d+`)
	expRE := regexp.MustCompile(`"expiresAt":(\d+)`)
	norm := func(s string) string {
		s = strings.ReplaceAll(s, base, "<AS>")
		s = stateRE.ReplaceAllString(s, "state=<STATE>")
		s = challengeRE.ReplaceAllString(s, "code_challenge=<CHALLENGE>")
		s = verifierRE.ReplaceAllString(s, "code_verifier=<VERIFIER>")
		s = portRE.ReplaceAllString(s, "127.0.0.1${1}<PORT>")
		return expRE.ReplaceAllStringFunc(s, func(m string) string {
			n := float64(0)
			for _, d := range expRE.FindStringSubmatch(m)[1] {
				n = n*10 + float64(d-'0')
			}
			left := n/1000 - float64(time.Now().Unix())
			for _, want := range []float64{3600, 7200} {
				if math.Abs(left-want) < 120 {
					return `"expiresAt":<NOW+` + itoa(int(want)) + `s>`
				}
			}
			return m
		})
	}
	var lines []string
	flush := func() {
		mu.Lock()
		for _, r := range reqs {
			lines = append(lines, norm(r))
		}
		reqs = nil
		mu.Unlock()
	}
	line := func(label string, res *ctResp) {
		t.Helper()
		flush()
		lines = append(lines, norm(label+" -> "+itoa(res.Status)+" "+string(res.Body)))
	}
	titleRE := regexp.MustCompile(`<title>[^<]*</title>|<h1>[^<]*</h1>|<p>[^<]*</p>`)
	callback := func(label, rawQuery string) {
		t.Helper()
		res := c.get("/mcp/oauth/callback?" + rawQuery)
		// The flow's requests after the callback are flushed by the next
		// line, once it settles.
		lines = append(lines, norm(label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+strings.Join(titleRE.FindAllString(string(res.Body), -1), " ")))
	}
	settle := func(label, p string) {
		t.Helper()
		var f *ctResp
		eventually(t, 20*time.Second, label, func() bool {
			f = c.get(p + "/oauth/flow")
			return f.Obj()["status"] == "done"
		})
		line(label, f)
	}
	stateOf := func(res *ctResp) string {
		u, err := url.Parse(str(res.Obj()["authUrl"]))
		if err != nil {
			t.Fatalf("authUrl: %s", res.Body)
		}
		return u.Query().Get("state")
	}

	id := uniq("ct-b74")
	p := "/api/mcp-servers/" + esc(id)
	t.Cleanup(func() { c.del(p + "/oauth") })
	start := map[string]any{"serverUrl": "  " + base + "/mcp  "}

	// route: GET /api/mcp-servers/:id/oauth/status
	line("status none", c.get(p+"/oauth/status"))
	// route: POST /api/mcp-servers/:id/oauth/start
	res := c.post(p+"/oauth/start", start)
	line("start", res)
	state := stateOf(res)
	// route: GET /api/mcp-servers/:id/oauth/flow
	line("flow pending", c.get(p+"/oauth/flow"))
	line("status registered", c.get(p+"/oauth/status"))
	// route: GET /mcp/oauth/callback
	callback("callback", "state="+url.QueryEscape(state)+"&code=c-1")
	settle("flow signed in", p)
	line("status signed in", c.get(p+"/oauth/status"))

	// Signing in again refreshes: no redirect.
	line("start again (refresh)", c.post(p+"/oauth/start", start))
	line("flow refreshed", c.get(p+"/oauth/flow"))
	line("status refreshed", c.get(p+"/oauth/status"))
	// route: DELETE /api/mcp-servers/:id/oauth
	line("revoke", c.del(p+"/oauth"))
	line("status revoked", c.get(p+"/oauth/status"))

	// A denied sign-in.
	res = c.post(p+"/oauth/start", start)
	line("start (deny)", res)
	callback("callback denied", "state="+url.QueryEscape(stateOf(res))+"&error=access_denied")
	settle("flow denied", p)
	line("status denied", c.get(p+"/oauth/status"))

	// A code the token endpoint rejects.
	res = c.post(p+"/oauth/start", start)
	line("start (bad code)", res)
	callback("callback bad code", "state="+url.QueryEscape(stateOf(res))+"&code=bad-code")
	settle("flow bad code", p)
	line("status bad code", c.get(p+"/oauth/status"))

	// Cancelling a sign-in that waits for its callback.
	res = c.post(p+"/oauth/start", start)
	line("start (cancel)", res)
	// route: POST /api/mcp-servers/:id/oauth/cancel
	line("cancel", c.post(p+"/oauth/cancel", nil))
	settle("flow cancelled", p)
	line("cancel again", c.post(p+"/oauth/cancel", nil))
	callback("callback after cancel", "state="+url.QueryEscape(stateOf(res))+"&code=c-2")
	line("revoke 2", c.del(p+"/oauth"))

	// The callback's own errors.
	callback("callback no state", "code=x")
	callback("callback empty state", "state=&code=x")
	callback("callback unknown state", "state=ct-b74-unknown&code=x")

	// A server whose authorization server cannot register clients.
	id2 := uniq("ct-b74-nodcr")
	p2 := "/api/mcp-servers/" + esc(id2)
	t.Cleanup(func() { c.del(p2 + "/oauth") })
	line("start (no registration)", c.post(p2+"/oauth/start", map[string]any{"serverUrl": base + "/nodcr"}))
	line("flow (no registration)", c.get(p2+"/oauth/flow"))
	line("status (no registration)", c.get(p2+"/oauth/status"))
	flush()

	idRE := regexp.MustCompile(regexp.QuoteMeta(id2) + `|` + regexp.QuoteMeta(id))
	for i := range lines {
		lines[i] = idRE.ReplaceAllStringFunc(lines[i], func(m string) string {
			if m == id {
				return "<ID>"
			}
			return "<ID2>"
		})
	}
	goldenCompare(t, "mcp_oauth_b74.golden.txt", lines)
}
