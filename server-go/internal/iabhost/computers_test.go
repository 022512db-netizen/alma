package iabhost

import (
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

// The routes of electron/herdr/computers.ts over the host socket.
func TestHerdrComputers(t *testing.T) {
	r := newRig(t, nil, false)
	RegisterComputers(r.reg, r.hub)
	const noApp = `{"error":{"code":"computers_unavailable","message":"other computers are reached through the Alma desktop app, which isn't connected to this server"}}`
	want(t, jsonx.MarshalString(routetest.Obj(t, r.reg, "GET", "/api/herdr/computers", "", 503)), noApp)
	want(t, jsonx.MarshalString(routetest.Obj(t, r.reg, "POST", "/api/herdr/computers/0123456789abcdef/send", `{}`, 503)), noApp)

	host := r.dial(HostPath, false)
	want(t, read(t, host), `{"type":"welcome","version":1,"engine":"E"}`)
	eventually(t, r.hub.Connected)
	type res struct {
		code int
		body string
	}
	do := func(method, target, body string) chan res {
		ch := make(chan res, 1)
		go func() {
			w, err := routetest.Do(t, r.reg, method, target, body)
			if err != nil {
				t.Error(err)
			}
			ch <- res{w.Code, strings.TrimSpace(w.Body.String())}
		}()
		return ch
	}
	ch := do("GET", "/api/herdr/computers", "")
	want(t, read(t, host), `{"type":"request","id":"r1","op":"herdr-computers","body":{}}`)
	write(t, host, `{"type":"response","id":"r1","status":200,"body":{"computers":[{"id":"0123456789abcdef","label":"Mac","state":"ready"}]}}`)
	if g := <-ch; g.code != 200 || g.body != `{"computers":[{"id":"0123456789abcdef","label":"Mac","state":"ready"}]}` {
		t.Fatal(g)
	}
	ch = do("POST", "/api/herdr/computers/0123456789abcdef/send?x=1&y=%20", `{"thread_id":"t","text":"hi","message_id":"m","n":1}`)
	want(t, read(t, host), `{"type":"request","id":"r2","op":"herdr-remote","body":{"host":"0123456789abcdef","method":"POST","path":"/api/herdr/send?x=1&y=%20","body":{"text":"hi","n":1}}}`)
	write(t, host, `{"type":"response","id":"r2","status":502,"body":{"error":"tunnel closed"}}`)
	if g := <-ch; g.code != 502 || g.body != `{"error":"tunnel closed"}` {
		t.Fatal(g)
	}
	ch = do("GET", "/api/herdr/computers/0123456789abcdef/workspaces/a%2Fb", "")
	want(t, read(t, host), `{"type":"request","id":"r3","op":"herdr-remote","body":{"host":"0123456789abcdef","method":"GET","path":"/api/herdr/workspaces/a%2Fb"}}`)
	write(t, host, `{"type":"response","id":"r3","body":[1]}`)
	if g := <-ch; g.code != 200 || g.body != `[1]` {
		t.Fatal(g)
	}
	// A body-less DELETE sends no body.
	ch = do("DELETE", "/api/herdr/computers/0123456789abcdef/x", "")
	want(t, read(t, host), `{"type":"request","id":"r4","op":"herdr-remote","body":{"host":"0123456789abcdef","method":"DELETE","path":"/api/herdr/x"}}`)
	write(t, host, `{"type":"response","id":"r4","status":204}`)
	<-ch

	// Not the regex route's (Node's next routes or its 404), or a body
	// express reads otherwise.
	for _, c := range []struct{ m, u, b string }{
		{"GET", "/api/herdr/computers/0123456789ABCDEF/x", ""},
		{"GET", "/API/herdr/computers/0123456789abcdef/x", ""},
		{"GET", "/api/herdr/computers/0123456789abcde/x", ""},
		{"POST", "/api/herdr/computers/0123456789abcdef/x", `[1]`},
	} {
		if _, err := routetest.Do(t, r.reg, c.m, c.u, c.b); !errors.Is(err, httpx.ErrDefer) {
			t.Fatal(c, err)
		}
	}
}

func TestRemoteBody(t *testing.T) {
	o := jsonx.NewObject()
	o.Set("a", 1.0)
	o.Set("thread_id", "t")
	o.Set("b", nil)
	if got := jsonx.MarshalString(remoteBody(o)); got != `{"a":1,"b":null}` {
		t.Fatal(got)
	}
}
