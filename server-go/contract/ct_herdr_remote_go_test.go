//go:build contract

package contract

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// The token contract.sh gives both servers (ALMA_TEST_HERDR_REMOTE_TOKEN).
const ctHerdrRemoteToken = "ct-herdr-remote-token_0123456789"

// ctRawHTTP sends one request with target exactly as given (no client-side
// cleaning or escaping) and reads the answer.
func ctRawHTTP(t *testing.T, method, target string, hdr map[string]string, body string) *ctResp {
	t.Helper()
	conn, br := ctRawDial(t, method, target, hdr, body)
	defer conn.Close()
	res, err := http.ReadResponse(br, &http.Request{Method: method})
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return &ctResp{Status: res.StatusCode, Header: res.Header, Body: data, t: t, what: method + " " + target}
}

func ctRawDial(t *testing.T, method, target string, hdr map[string]string, body string) (net.Conn, *bufio.Reader) {
	t.Helper()
	host := strings.TrimPrefix(ctBase, "http://")
	conn, err := net.DialTimeout("tcp", host, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: %s\r\n", method, target, host)
	if _, ok := hdr["Connection"]; !ok {
		b.WriteString("Connection: close\r\n")
	}
	for k, v := range hdr {
		fmt.Fprintf(&b, "%s: %s\r\n", k, v)
	}
	if body != "" {
		fmt.Fprintf(&b, "Content-Length: %d\r\n", len(body))
	}
	b.WriteString("\r\n")
	b.WriteString(body)
	if _, err := io.WriteString(conn, b.String()); err != nil {
		t.Fatal(err)
	}
	return conn, bufio.NewReader(conn)
}

// ctRawWS opens a WebSocket at target exactly as given and reports how the
// server ends it: "close <code> <reason>", or the HTTP status when it does
// not upgrade.
func ctRawWS(t *testing.T, target string, hdr map[string]string) string {
	t.Helper()
	h := map[string]string{
		"Connection":            "Upgrade",
		"Upgrade":               "websocket",
		"Sec-WebSocket-Key":     "dGhlIHNhbXBsZSBub25jZQ==",
		"Sec-WebSocket-Version": "13",
	}
	for k, v := range hdr {
		h[k] = v
	}
	conn, br := ctRawDial(t, http.MethodGet, target, h, "")
	defer conn.Close()
	res, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		return "error " + err.Error()
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		data, _ := io.ReadAll(res.Body)
		return fmt.Sprintf("http %d %s", res.StatusCode, data)
	}
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		return "eof"
	}
	n := int(head[1] & 0x7f)
	switch n {
	case 126:
		var l [2]byte
		io.ReadFull(br, l[:])
		n = int(binary.BigEndian.Uint16(l[:]))
	case 127:
		return "frame too long"
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(br, payload); err != nil {
		return "eof"
	}
	if op := head[0] & 0x0f; op != 8 {
		return fmt.Sprintf("frame op %d %q", op, payload)
	}
	if n < 2 {
		return "close"
	}
	return fmt.Sprintf("close %d %s", binary.BigEndian.Uint16(payload), payload[2:])
}

func TestCtHerdrRemoteGo(t *testing.T) {
	const T, H = ctHerdrRemoteToken, "0123456789abcdef"
	base := "/api/herdr-remote/" + T + "/" + H
	uuid := "0F1E2D3C-4B5A-6978-8796-A5B4C3D2E1F0"
	rec := &b32Rec{}
	paths := []string{
		"/api/herdr-remote/",
		"/api/herdr-remote",
		"/api/herdr-remotex/abc",
		"/API/HERDR-REMOTE/" + T + "/" + H + "/api/herdr/info",
		"/api/Herdr-Remote/" + T + "/" + H + "/api/herdr/info",
		"/api/herdr-remote//" + T + "/" + H + "/api/herdr/info",
		"/api/herdr-remote/abc/" + H + "/api/herdr/info",
		"/api/herdr-remote/" + T + "x/" + H + "/api/herdr/info",
		"/api/herdr-remote/" + T[:len(T)-1] + "/" + H + "/api/herdr/info",
		"/api/herdr-remote/" + T + "/0123456789ABCDEF/api/herdr/info",
		"/api/herdr-remote/" + T + "/0123456789abcde/api/herdr/info",
		"/api/herdr-remote/" + T + "/" + H,
		base + "/",
		base + "/api/herdr/info",
		base + "/api/herdr/info?x=1&y=%zz",
		base + "/api/herdr/info/",
		base + "/api/herdr/",
		base + "/api/herdr",
		base + "/api/herdr%2Finfo",
		// (A malformed escape such as %zz never gets this far in Go:
		// net/http answers 400 itself. PLAN.md, herdr-remote.)
		base + "/api/herdr/%C0%80",
		base + "/api/herdr/%E0%A4",
		base + "/api/herdr/%ED%A0%80",
		base + "/api/herdr/%C3%A9",
		base + "/api/herdr/a..b",
		base + "/api/herdr/a%2e%2eb",
		base + "/api/herdr/x/../y",
		base + "/api/herdr/a%5Cb",
		base + "/api/herdr/a%0Ab",
		base + "/api/herdr//x",
		base + "/api/HERDR/info",
		base + "/ws/herdr",
		base + "/ws/herdr/chat",
		base + "/ws/herdr/Chat",
		base + "/ws/herdr/chat/x",
		base + "/ws/screen",
		base + "/ws/screen/",
		base + "/ws/chrome",
		base + "/api/simulators",
		base + "/api/simulators/" + uuid + "/boot",
		base + "/api/simulators/" + strings.ToLower(uuid) + "/shutdown",
		base + "/api/simulators/android:emulator-5554/shutdown",
		base + "/api/simulators/android:/boot",
		base + "/api/simulators/x/boot",
		base + "/api/simulators/" + uuid,
		base + "/ws/simulator/" + uuid,
		base + "/ws/simulator/android:Pixel_8.API-35",
		base + "/ws/simulator/" + uuid + "/x",
	}
	// route: USE /api/herdr-remote/
	for _, p := range paths {
		rec.resp("GET "+p, ctRawHTTP(t, http.MethodGet, p, nil, ""), true)
	}
	rec.resp("HEAD good", ctRawHTTP(t, http.MethodHead, base+"/api/herdr/info", nil, ""), true)
	rec.resp("HEAD bad", ctRawHTTP(t, http.MethodHead, base+"/nope", nil, ""), true)
	jsonH := map[string]string{"Content-Type": "application/json"}
	rec.resp("POST good json", ctRawHTTP(t, http.MethodPost, base+"/api/herdr/rpc", jsonH, `{"method":"ping"}`), true)
	rec.resp("POST good bad json", ctRawHTTP(t, http.MethodPost, base+"/api/herdr/rpc", jsonH, `{nope`), true)
	rec.resp("POST bad json", ctRawHTTP(t, http.MethodPost, "/api/herdr-remote/abc/"+H+"/api/herdr/rpc", jsonH, `{nope`), true)
	// Node's body parsers refuse these two before the route (Go defers
	// them): the status only, as the 400 page holds a stack trace.
	rec.line("%s -> %d", "POST upper bad json", ctRawHTTP(t, http.MethodPost, "/API/herdr-remote/abc/"+H+"/api/herdr/rpc", jsonH, `{nope`).Status)
	rec.line("%s -> %d", "POST gzip", ctRawHTTP(t, http.MethodPost, base+"/api/herdr/rpc", map[string]string{"Content-Encoding": "gzip"}, "not gzip").Status)
	rec.resp("POST identity", ctRawHTTP(t, http.MethodPost, base+"/api/herdr/rpc", map[string]string{"Content-Encoding": "identity"}, "x"), true)
	rec.resp("POST form", ctRawHTTP(t, http.MethodPost, base+"/api/herdr/upload", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "a=1"), true)
	rec.resp("PUT", ctRawHTTP(t, http.MethodPut, base+"/api/herdr/mutes", jsonH, `{"tab":"x"}`), true)
	rec.resp("PATCH", ctRawHTTP(t, http.MethodPatch, base+"/api/herdr/x", nil, ""), true)
	rec.resp("DELETE", ctRawHTTP(t, http.MethodDelete, base+"/api/herdr/live-activity", nil, ""), true)
	rec.resp("DELETE bad", ctRawHTTP(t, http.MethodDelete, base+"/x", nil, ""), true)
	etag := ctRawHTTP(t, http.MethodGet, base+"/api/herdr/info", nil, "").Header.Get("ETag")
	rec.resp("GET if-none-match", ctRawHTTP(t, http.MethodGet, base+"/api/herdr/info", map[string]string{"If-None-Match": etag}, ""), true)

	// route: WS /api/herdr-remote/:rest
	// Only pathnames under the prefix: Node's later socket handlers own the
	// rest.
	var wsPaths []string
	for _, p := range paths {
		if strings.HasPrefix(p, "/api/herdr-remote/") {
			wsPaths = append(wsPaths, p)
		}
	}
	for _, p := range append(wsPaths,
		base+"/ws/herdr?client=desktop",
		base+"/ws/herdr?",
		base+"/ws/herdr/./chat",
		base+"/ws/herdr/x/../chat",
		base+"/ws/herdr/%2e%2E/screen",
		"/api/herdr-remote/x/../"+T+"/"+H+"/ws/herdr",
		"/api/x/../herdr-remote/"+T+"/"+H+"/ws/herdr",
		base+"/ws/herdr/%63hat",
		base+"/ws/s%63reen",
		base+"/ws/herdr/ch{a}t",
		base+"/ws/herdr/ch%7Ba%7Dt",
		base+"/ws/simulator/"+uuid+"%2Fx",
	) {
		rec.line("WS %s -> %s", p, ctRawWS(t, p, nil))
	}

	// Node's URL turns backslashes into slashes. The proxy's ReverseProxy
	// re-escapes a backslash (%5C) on the way to Node, which then sees
	// another path and leaves the socket open: only node mode and Go's own
	// socket handler show what Node does (PLAN.md, herdr-remote).
	if bs := `/api\herdr-remote\` + T + `\` + H + `\ws\herdr`; ctServer() == "node" || (ctServer() == "go" && os.Getenv("ALMA_NODE_HERDR_REMOTE_WS") != "1") {
		if got := ctRawWS(t, bs, nil); got != "close 4404 unknown host" {
			t.Errorf("WS %s -> %s, want close 4404 unknown host", bs, got)
		}
	}

	// A phone removed in Settings is refused before the path is looked at.
	c := newClient(t)
	tok := ctAPNsToken()
	devID := "ct-" + tok[:20]
	name := uniq("CT herdr-remote phone")
	t.Cleanup(func() { c.del("/api/mobile/push-devices/" + tok) })
	c.post("/api/mobile/push-devices", map[string]any{"token": tok, "deviceId": devID, "deviceName": name, "appVersion": "9.9"}).Want(200)
	var id string
	for _, p := range c.get("/api/mobile-relay/status").Want(200).Obj()["phones"].(map[string]any)["devices"].([]any) {
		if dig(p, "name") == name {
			id = str(dig(p, "id"))
		}
	}
	if id == "" {
		t.Fatalf("registered phone %q not among paired phones", name)
	}
	c.del("/api/mobile-relay/phones/" + esc(id)).Want(200)
	rev := map[string]string{"X-Alma-Device": devID}
	rec.resp("GET revoked good", ctRawHTTP(t, http.MethodGet, base+"/api/herdr/info", rev, ""), true)
	rec.resp("GET revoked bad", ctRawHTTP(t, http.MethodGet, "/api/herdr-remote/x", rev, ""), true)
	rec.line("WS revoked good -> %s", ctRawWS(t, base+"/ws/herdr", rev))
	rec.line("WS revoked bad -> %s", ctRawWS(t, "/api/herdr-remote/x", rev))
	goldenCompare(t, "herdr-remote-go.golden.txt", rec.lines)
}
