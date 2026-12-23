package chromerelay

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// toolExt answers RunTool's requests: fn gets the method (the CDP method
// for cdp.send) and its params and returns the result JSON, or "!msg" for
// an error. It records each request as "id-prefix method params".
type toolExt struct {
	mu   sync.Mutex
	reqs []string
}

func (x *toolExt) serve(e *ext, fn func(method string, params *jsonx.Object) string) {
	for {
		m, err := e.read()
		if err != nil {
			return
		}
		id, _ := m.Val("id").(string)
		method, _ := m.Val("method").(string)
		params, _ := jsonx.AsObject(m.Val("params"))
		x.mu.Lock()
		x.reqs = append(x.reqs, id[:strings.IndexByte(id, '_')+1]+" "+method+" "+string(jsonx.Marshal(params)))
		x.mu.Unlock()
		if method == "cdp.send" {
			method, _ = params.Val("method").(string)
			params, _ = jsonx.AsObject(params.Val("params"))
		}
		res := fn(method, params)
		if strings.HasPrefix(res, "!") {
			e.send(`{"id":"` + id + `","error":{"message":` + jsonx.MarshalString(res[1:]) + `}}`)
		} else {
			e.send(`{"id":"` + id + `","result":` + res + `}`)
		}
	}
}

func (x *toolExt) take() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	r := x.reqs
	x.reqs = nil
	return r
}

func TestRunTool(t *testing.T) {
	f := newFixture(t, Config{})
	e := connected(t, f)
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG-ct"))
	shot := `{"success":true,"image_base64":"` + png + `","width":800,"height":600,"url":"https://a.example/","title":"A"}`
	x := &toolExt{}
	go x.serve(e, func(method string, params *jsonx.Object) string {
		switch method {
		case "tabs.list":
			return `[{"id":1,"url":"https://a.example/","title":"A","active":true}]`
		case "tabs.create":
			return `null`
		case "tabs.close":
			return `{"success":true,"tabId":1}`
		case "tabs.navigate":
			if params.Val("tabId") == 2.0 {
				return `"ab"`
			}
			return `{"url":"https://b.example/","title":"B"}`
		case "tabs.screenshot":
			if params.Val("tabId") == 9.0 {
				return `{"success":false}`
			}
			return shot
		case "Runtime.evaluate":
			if expr(params) == "boom" {
				return "!cdp failed"
			}
			return `{"result":{"type":"undefined"}}`
		}
		return "!unsupported " + method
	})
	run := func(name, in string) (string, error) {
		t.Helper()
		out, err := f.hub.RunTool(context.Background(), name, []byte(in))
		return string(out), err
	}
	for _, c := range []struct{ name, in, out, err string }{
		{"ChromeRelayListTabs", `{}`, `{"tabs":[{"id":1,"url":"https://a.example/","title":"A","active":true}]}`, ""},
		{"ChromeRelayNavigate", `{"url":"https://b.example/"}`, "", "Cannot read properties of null (reading 'url')"},
		{"ChromeRelayNavigate", `{"tabId":1,"url":"https://b.example/"}`, `{"url":"https://b.example/","title":"B","tabId":1}`, ""},
		{"ChromeRelayNavigate", `{"tabId":2,"url":"x"}`, `{"0":"a","1":"b","tabId":2}`, ""},
		{"ChromeRelayScroll", `{"tabId":1,"direction":"up","amount":500}`, `{"success":true}`, ""},
		{"ChromeRelayBack", `{"tabId":1}`, `{"success":true}`, ""},
		{"ChromeRelayForward", `{"tabId":1}`, `{"success":true}`, ""},
		{"ChromeRelayCloseTab", `{"tabId":1}`, `{"success":true,"tabId":1}`, ""},
		{"ChromeRelayEval", `{"tabId":1,"code":"boom"}`, `{"result":"","error":"cdp failed"}`, ""},
		{"ChromeRelayScreenshot", `{"tabId":9}`, `{"success":false,"error":"Screenshot failed"}`, ""},
	} {
		out, err := run(c.name, c.in)
		if c.err != "" {
			if err == nil || err.Error() != c.err {
				t.Errorf("%s %s: err %v, want %s", c.name, c.in, err, c.err)
			}
			continue
		}
		if err != nil || out != c.out {
			t.Errorf("%s %s: %s %v, want %s", c.name, c.in, out, err, c.out)
		}
	}
	reqs := x.take()
	for _, r := range reqs {
		if !strings.HasPrefix(r, "treq_ ") {
			t.Errorf("request %s: not a turn's (treq_)", r)
		}
	}
	joined := strings.Join(reqs, "\n")
	for _, w := range []string{
		`treq_ tabs.create {"url":"https://b.example/","active":false}`,
		`treq_ cdp.send {"tabId":1,"method":"Runtime.evaluate","params":{"expression":"window.scrollBy(0, -500)","returnByValue":true}}`,
		`treq_ cdp.send {"tabId":1,"method":"Runtime.evaluate","params":{"expression":"history.back()","returnByValue":true}}`,
		`treq_ cdp.send {"tabId":1,"method":"Runtime.evaluate","params":{"expression":"history.forward()","returnByValue":true}}`,
		`treq_ tabs.close {"tabId":1}`,
	} {
		if !strings.Contains(joined, w) {
			t.Errorf("no request %s in\n%s", w, joined)
		}
	}

	// The screenshot is saved in full; under 1024px wide the model gets it as is.
	out, err := run("ChromeRelayScreenshot", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := jsonx.Parse([]byte(out))
	o, _ := jsonx.AsObject(v)
	p, _ := o.Val("full_image_path").(string)
	t.Cleanup(func() { os.Remove(p) })
	if b, err := os.ReadFile(p); err != nil || string(b) != "\x89PNG-ct" {
		t.Fatalf("full image %q %v", b, err)
	}
	o.Delete("full_image_path")
	if w := `{"success":true,"image_base64":"` + png + `","width":800,"height":600,"url":"https://a.example/","title":"A"}`; string(jsonx.Marshal(o)) != w {
		t.Fatalf("screenshot %s\nwant %s", jsonx.Marshal(o), w)
	}
	if r := x.take(); len(r) != 1 || r[0] != `treq_ tabs.screenshot {}` {
		t.Fatalf("requests %q", r)
	}

	// Node's own requests (ServeNode, the routes) stay req_.
	if _, err := f.hub.Request("tabs.list", nil); err != nil {
		t.Fatal(err)
	}
	if r := x.take(); len(r) != 1 || !strings.HasPrefix(r[0], "req_ tabs.list") {
		t.Fatalf("requests %q", r)
	}
}

func TestRunToolHung(t *testing.T) {
	f := newFixture(t, Config{})
	e := connected(t, f)
	go func() {
		m, _ := e.read()
		e.send(`{"id":"` + m.Val("id").(string) + `","error":{"message":{"toString":1}}}`)
	}()
	_, err := f.hub.RunTool(context.Background(), "ChromeRelayListTabs", []byte(`{}`))
	if !f.hub.Hung(err) {
		t.Fatalf("err %v", err)
	}
}

func TestCloseTabRoute(t *testing.T) {
	f := newFixture(t, Config{})
	call := func(body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/chrome-relay/tabs/close", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if err := f.hub.closeTab(rec, req, []byte(body), false); err != nil {
			t.Fatalf("closeTab returned unexpected error: %v", err)
		}
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	if code, body := call(`{}`); code != 400 || !strings.Contains(body, "tabId is required") {
		t.Fatalf("missing tabId: %d %s", code, body)
	}
	if code, body := call(`{"tabId":42}`); code != 500 || !strings.Contains(body, "not connected") {
		t.Fatalf("disconnected: %d %s", code, body)
	}
	e := connected(t, f)
	x := &toolExt{}
	go x.serve(e, func(method string, params *jsonx.Object) string {
		if method == "tabs.close" && params.Val("tabId") == 42.0 {
			return `{"success":true,"tabId":42}`
		}
		return "!unexpected " + method
	})
	if code, body := call(`{"tabId":42}`); code != 200 || body != `{"success":true,"tabId":42}` {
		t.Fatalf("connected closeTab: %d %s", code, body)
	}
	if reqs := x.take(); len(reqs) != 1 || reqs[0] != `req_ tabs.close {"tabId":42}` {
		t.Fatalf("requests = %v", reqs)
	}
}

func TestRunToolCloseTabPrunesAttachedTabsAndPropagatesError(t *testing.T) {
	f := newFixture(t, Config{})
	e := connected(t, f)
	e.send(`{"type":"status","attachedTabs":[42]}`)
	waitFor(t, "attached", func() bool { return string(jsonx.Marshal(f.hub.AttachedTabs())) == "[42]" })

	x := &toolExt{}
	go x.serve(e, func(method string, params *jsonx.Object) string {
		if method == "tabs.close" {
			if params.Val("tabId") == 42.0 {
				return `{"success":true,"tabId":42}`
			}
			return "!No tab with id: 757718888."
		}
		return "!unexpected " + method
	})

	out, err := f.hub.RunTool(context.Background(), "ChromeRelayCloseTab", []byte(`{"tabId":42}`))
	if err != nil || string(out) != `{"success":true,"tabId":42}` {
		t.Fatalf("close 42: %s %v", out, err)
	}
	if got := string(jsonx.Marshal(f.hub.AttachedTabs())); got != "[]" {
		t.Fatalf("attachedTabs after ChromeRelayCloseTab = %s, want []", got)
	}

	if _, err := f.hub.RunTool(context.Background(), "ChromeRelayCloseTab", []byte(`{"tabId":757718888}`)); err == nil || err.Error() != "No tab with id: 757718888." {
		t.Fatalf("close missing tab: err=%v", err)
	}
}
