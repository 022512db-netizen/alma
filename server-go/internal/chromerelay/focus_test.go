package chromerelay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// An agent's new tab opens behind the one the person is looking at and is
// told to act as if in front; only `active: true` (alma browser open --front)
// brings it forward (Discord: dcca233). And Enter carries its text, without
// which Chrome sends no form.
func TestAgentTabsStayBehind(t *testing.T) {
	f := newFixture(t, Config{})
	e := connected(t, f)
	x := &toolExt{}
	emulate := true
	go x.serve(e, func(method string, params *jsonx.Object) string {
		switch method {
		case "tabs.create":
			return `{"id":7,"url":"","title":""}`
		case "tabs.list":
			return `[{"id":7,"url":"https://a.example/","title":"A"}]`
		case "Emulation.setFocusEmulationEnabled":
			if !emulate {
				return "!Cannot access a chrome:// URL"
			}
			return `{}`
		case "Input.dispatchKeyEvent":
			return `{}`
		case "Runtime.evaluate":
			switch ex := expr(params); {
			case strings.Contains(ex, "el.focus();"):
				return value(`{"success":true,"isContentEditable":false,"isInput":true}`)
			case strings.Contains(ex, "nativeSetter.call(el"):
				return value(`{"success":true}`)
			case strings.Contains(ex, "return el ? ("):
				return value(`{"tag":"input","visible":true,"editable":true,"id":"q"}`)
			}
			return value(`""`)
		}
		return "!unsupported " + method
	})
	create := func(body string) []string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/chrome-relay/tabs/create", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if err := f.hub.createTab(rec, req, []byte(body), false); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != 200 || got != `{"id":7,"url":"https://a.example/","title":"A"}` {
			t.Fatalf("create %s: %d %s", body, rec.Code, got)
		}
		return x.take()
	}
	const front = `req_ cdp.send {"tabId":7,"method":"Emulation.setFocusEmulationEnabled","params":{"enabled":true}}`
	for _, c := range []struct {
		body string
		want []string
	}{
		{`{"url":"https://a.example/"}`, []string{`req_ tabs.create {"url":"https://a.example/","active":false}`, front, `req_ tabs.list {}`}},
		{`{}`, []string{`req_ tabs.create {"active":false}`, front, `req_ tabs.list {}`}},
		{`{"url":"https://a.example/","active":true}`, []string{`req_ tabs.create {"url":"https://a.example/","active":true}`, `req_ tabs.list {}`}},
	} {
		if got := create(c.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("create %s:\n%s\nwant\n%s", c.body, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
	// A page that can't be debugged still opens.
	emulate = false
	create(`{"url":"https://a.example/"}`)
	emulate = true

	out, err := f.hub.RunTool(context.Background(), "ChromeRelayNavigate", []byte(`{"url":"https://a.example/"}`))
	if err != nil || string(out) != `{"url":"https://a.example/","title":"A","tabId":7}` {
		t.Fatalf("navigate: %s %v", out, err)
	}
	if got := x.take(); len(got) != 3 || got[0] != `treq_ tabs.create {"url":"https://a.example/","active":false}` || got[1] != "t"+front {
		t.Fatalf("navigate asked\n%s", strings.Join(got, "\n"))
	}

	if ty, err := f.hub.Type(7.0, "#q", "hi", true); err != nil || ty.Val("success") != true {
		t.Fatalf("type: %s %v", jsonx.MarshalString(ty), err)
	}
	var keys []string
	for _, r := range x.take() {
		if strings.Contains(r, "Emulation.") || strings.Contains(r, "Input.") {
			keys = append(keys, r)
		}
	}
	const key = `"key":"Enter","code":"Enter","windowsVirtualKeyCode":13,"nativeVirtualKeyCode":13`
	want := []string{front,
		`req_ cdp.send {"tabId":7,"method":"Input.dispatchKeyEvent","params":{"type":"keyDown",` + key + `,"text":"\r"}}`,
		`req_ cdp.send {"tabId":7,"method":"Input.dispatchKeyEvent","params":{"type":"keyUp",` + key + `}}`}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("type --enter sent\n%s\nwant\n%s", strings.Join(keys, "\n"), strings.Join(want, "\n"))
	}
}
