//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestCtWeixinQRIdleG23: the WeChat QR login against the auth mock standing
// in for ilinkai.weixin.qq.com (no real service is reached: the confirmed
// login's base URL is a closed local port), compared with Node
// (testdata/weixin-qr-idle-g23.golden.txt). With the WeixinBot in Go, a
// lazy server's idle Node is not started for the QR: only the confirmed
// scan wakes it, as "weixin start" ('start' connects Node's bridge to the
// brain). Run alone on a fresh lazy server (ALMA_CT_LAZY_FRESH=1) to see
// the wake reason.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestCtWeixinQRIdleG23 sh scripts/contract.sh node
func TestCtWeixinQRIdleG23(t *testing.T) {
	c := newClient(t)
	m := ctAuthServer(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	wakeLines := func() []string {
		b, _ := os.ReadFile(logf)
		var out []string
		for _, l := range strings.Split(string(b), "\n") {
			if i := strings.Index(l, "[GoLazy] wake "); i >= 0 {
				out = append(out, l[i+len("[GoLazy] wake "):])
			}
		}
		return out
	}
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go" && logf != ""
	idleAtStart := lazy && len(wakeLines()) == 0

	const ilink = "/ilinkai.weixin.qq.com/ilink/bot/"
	var confirm atomic.Bool
	m.json("GET", ilink+"get_bot_qrcode", 200, map[string]any{"ret": 0, "qrcode": "ct qr/g23", "qrcode_img_content": "https://liteapp.weixin.qq.com/q/ct-g23"})
	m.on("GET", ilink+"get_qrcode_status", func(w http.ResponseWriter, _ *http.Request, _ string) {
		if !confirm.Load() {
			time.Sleep(200 * time.Millisecond)
			ctAuthWrite(w, 200, map[string]any{"status": "wait"})
			return
		}
		ctAuthWrite(w, 200, map[string]any{"status": "confirmed", "bot_token": "ct-g23-token", "ilink_bot_id": "g23@im.bot", "ilink_user_id": "g23@im.wechat", "baseurl": "http://127.0.0.1:9"})
	})
	wxDir := filepath.Join(os.Getenv("ALMA_CT_DATA"), "weixin-state")
	creds := filepath.Join(wxDir, "credentials.json")
	os.Remove(creds)
	t.Cleanup(func() {
		c.post("/api/weixin/logout", map[string]any{})
		os.Remove(creds)
		os.Remove(filepath.Join(wxDir, "cursor.json"))
	})

	qr := regexp.MustCompile(`"data:image/png;base64,[A-Za-z0-9+/=]+"`)
	var lines []string
	record := func(label string, r *ctResp) {
		lines = append(lines, fmt.Sprintf("%s %d %s", label, r.Status, qr.ReplaceAllString(strings.TrimSpace(string(r.Body)), `"<png>"`)))
	}
	status := func(label string) {
		o := c.get("/api/weixin/status").Want(200).Obj()
		lines = append(lines, fmt.Sprintf("%s loggedIn=%v", label, o["loggedIn"]))
	}
	until := func(what string, ok func() bool) {
		deadline := time.Now().Add(15 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	record("qrcode", c.get("/api/weixin/qrcode"))
	record("qrcode again", c.get("/api/weixin/qrcode"))
	until("first poll", func() bool { return m.hitCount("GET", ilink+"get_qrcode_status") > 0 })
	if idleAtStart {
		if w := wakeLines(); len(w) != 0 {
			t.Errorf("lazy: the QR woke Node: %q", w)
		}
	}
	confirm.Store(true)
	until("credentials", func() bool { _, err := os.Stat(creds); return err == nil })
	until("logged in", func() bool { return c.get("/api/weixin/status").Want(200).Obj()["loggedIn"] == true })
	raw, _ := os.ReadFile(creds)
	lines = append(lines, "credentials "+strings.ReplaceAll(string(raw), "\n", "\\n"))
	status("status in")
	record("qrcode in", c.get("/api/weixin/qrcode"))
	record("logout", c.post("/api/weixin/logout", map[string]any{}))
	_, err := os.Stat(creds)
	lines = append(lines, fmt.Sprintf("credentials gone=%v", os.IsNotExist(err)))
	status("status out")
	if idleAtStart {
		if w := wakeLines(); len(w) != 1 || w[0] != "weixin start" {
			t.Errorf("lazy: wakes %q, want [weixin start]", w)
		}
	}

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "weixin-qr-idle-g23.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", got)
		return
	}
	want, _ := os.ReadFile(golden)
	if got != string(want) {
		t.Fatalf("differs from %s; got:\n%s\nwant:\n%s", golden, got, want)
	}
}
