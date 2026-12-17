package herdr

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/nodebridge"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fakeRPC struct {
	calls     []string
	params    any
	hasParams bool
	found     bool
	err       error
}

func (f *fakeRPC) call(_ context.Context, method string, params any, has bool) (*nodebridge.Answer, bool, error) {
	f.calls = append(f.calls, method)
	f.params, f.hasParams = params, has
	if f.err != nil || !f.found {
		return nil, false, f.err
	}
	return &nodebridge.Answer{Status: 502, Body: `{"error":{"code":"herdr_unavailable","message":"x"}}`}, true, nil
}

func rpcReg(f *fakeRPC) *router.Registry {
	reg := router.New("")
	(&Service{DataDir: "unused", RPC: f.call}).Register(reg)
	return reg
}

func TestRPCChecks(t *testing.T) {
	f := &fakeRPC{found: true}
	reg := rpcReg(f)
	for _, body := range []string{"", "{}", `{"method":""}`, `{"method":3}`, `{"params":{}}`} {
		got := routetest.Obj(t, reg, "POST", "/api/herdr/rpc", body, 400)
		if s := jsonx.MarshalString(got); s != `{"error":{"code":"bad_request","message":"expected {method, params}"}}` {
			t.Fatalf("%q: %s", body, s)
		}
	}
	for _, m := range []string{"server.stop", "pane.list2", "Pane.list", "pane.list\n", "agent.wait", "a.b.list"} {
		got := routetest.Obj(t, reg, "POST", "/api/herdr/rpc", jsonx.MarshalString(map[string]any{"method": m}), 403)
		want := jsonx.NewObject()
		e := jsonx.NewObject()
		e.Set("code", "forbidden")
		e.Set("message", m+" is not available from the phone")
		want.Set("error", e)
		if jsonx.MarshalString(got) != jsonx.MarshalString(want) {
			t.Fatalf("%q: %s", m, jsonx.MarshalString(got))
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("checks called herdr: %v", f.calls)
	}
	for _, body := range []string{"[1]", "{bad", `{"method":"ping","params":"\udc00"}`, "{\"method\":\"ping\xff\"}"} {
		if _, err := routetest.Do(t, reg, "POST", "/api/herdr/rpc", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%q: %v, want defer", body, err)
		}
	}
}

func TestRPCCall(t *testing.T) {
	f := &fakeRPC{found: true}
	reg := rpcReg(f)
	w, err := routetest.Do(t, reg, "POST", "/api/herdr/rpc", `{"method":"workspace_x.list","params":{"a":1}}`)
	if err != nil || w.Code != 502 || w.Body.String() != `{"error":{"code":"herdr_unavailable","message":"x"}}` {
		t.Fatalf("%v %d %s", err, w.Code, w.Body)
	}
	if !f.hasParams || jsonx.MarshalString(f.params) != `{"a":1}` {
		t.Fatalf("params %v %v", f.hasParams, f.params)
	}
	if _, err := routetest.Do(t, reg, "POST", "/api/herdr/rpc", `{"method":"ping"}`); err != nil || f.hasParams {
		t.Fatalf("no params: %v %v", err, f.hasParams)
	}

	f.found = false
	if _, err := routetest.Do(t, reg, "POST", "/api/herdr/rpc", `{"method":"ping"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("no herdr service: %v", err)
	}
	f.err = &net.OpError{Op: "dial", Err: errors.New("refused")}
	if _, err := routetest.Do(t, reg, "POST", "/api/herdr/rpc", `{"method":"ping"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bridge unreachable: %v", err)
	}
	f.err = errors.New("EOF")
	got := routetest.Obj(t, reg, "POST", "/api/herdr/rpc", `{"method":"pane.send_text"}`, 502)
	if s := jsonx.MarshalString(got); s != `{"error":{"code":"herdr_unavailable","message":"Alma's server could not reach herdr"}}` {
		t.Fatalf("bridge broke: %s", s)
	}
}

func TestRPCNormalizesHerdrPaneRefPrefix(t *testing.T) {
	f := &fakeRPC{found: true}
	reg := rpcReg(f)
	_, err := routetest.Do(t, reg, "POST", "/api/herdr/rpc", `{"method":"pane.read","params":{"pane_id":"herdr:hc:t42","source":"visible"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !f.hasParams || jsonx.MarshalString(f.params) != `{"pane_id":"hc:t42","source":"visible"}` {
		t.Fatalf("params = %s, want stripped pane_id hc:t42", jsonx.MarshalString(f.params))
	}
}
